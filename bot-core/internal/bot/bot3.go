package bot

import (
	"Trainsales/internal/worker"
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Структуры для получения сообщений от Telegram
type Update struct {
	UpdateID int     `json:"update_id"`
	Message  Message `json:"message"`
}

type Message struct {
	Chat Chat   `json:"chat"`
	Text string `json:"text"`
}

type Chat struct {
	ID int64 `json:"id"`
}

type Bot struct {
	token     string
	client    *http.Client
	worker    *worker.Worker
	offset    int
	// Храним состояние диалога для каждого чата
	states    map[int64]*UserState
	stateMu   sync.RWMutex
}

type UserState struct {
	Step string // "await_from", "await_to", "await_date"
	From string
	To   string
}

func NewBot(token string, w *worker.Worker) *Bot {
	return &Bot{
		token:  token,
		client: &http.Client{Timeout: 60 * time.Second},
		worker: w,
		states: make(map[int64]*UserState),
	}
}

// Запуск прослушивания сообщений (Long Polling)
func (b *Bot) Start(ctxDone chan struct{}) {
	log.Println("[Telegram Bot] Запущен прием сообщений...")
	for {
		select {
		case <-ctxDone:
			return
		default:
			b.pollUpdates()
		}
	}
}

func (b *Bot) pollUpdates() {
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=30&offset=%d", b.token, b.offset)
	resp, err := b.client.Get(endpoint)
	if err != nil {
		time.Sleep(3 * time.Second)
		return
	}
	defer resp.Body.Close()

	var result struct {
		Ok     bool     `json:"ok"`
		Result []Update `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return
	}

	for _, update := range result.Result {
		b.offset = update.UpdateID + 1
		if update.Message.Text != "" {
			b.handleMessage(update.Message.Chat.ID, update.Message.Text)
		}
	}
}

func (b *Bot) handleMessage(chatID int64, text string) {
	text = strings.TrimSpace(text)
	lowerText := strings.ToLower(text)

	// Команда перезапуска
	if lowerText == "/start" || lowerText == "отмена" {
		b.stateMu.Lock()
		b.states[chatID] = &UserState{Step: "await_from"}
		b.stateMu.Unlock()
		b.sendMessage(chatID, "🚆 Привет! Я помогу найти билеты.\n\n<b>Откуда вы хотите поехать?</b> (напишите город)", nil)
		return
	}

	b.stateMu.Lock()
	state, exists := b.states[chatID]
	if !exists {
		b.stateMu.Unlock()
		b.sendMessage(chatID, "Нажмите /start для начала поиска.", nil)
		return
	}
	b.stateMu.Unlock()

	switch state.Step {
	case "await_from":
		state.From = text
		state.Step = "await_to"
		b.sendMessage(chatID, fmt.Sprintf("Отлично, откуда: <b>%s</b>.\n\n<b>Куда едем?</b>", text), nil)

	case "await_to":
		state.To = text
		state.Step = "await_date"
		b.sendMessage(chatID, "Принято.\n\n<b>Введите дату поездки в формате ГГГГ-ММ-ДД</b> (например, 2026-12-30):", nil)

	case "await_date":
		if len(text) != 10 || text[4] != '-' || text[7] != '-' {
			b.sendMessage(chatID, "❌ Неверный формат. Введите дату как <b>ГГГГ-ММ-ДД</b>:", nil)
			return
		}

		req := worker.Request{
			ChatID:         chatID,
			From:           state.From,
			To:             state.To,
			Date:           text,
			NumberOfPeople: 1, // По умолчанию 1 пассажир
		}

		id, err := b.worker.AddRequest(req)
		if err != nil {
			b.sendMessage(chatID, "❌ Ошибка базы данных. Попробуйте позже.", nil)
			log.Printf("Ошибка добавления заявки: %v", err)
			return
		}

		// Сбрасываем состояние
		b.stateMu.Lock()
		delete(b.states, chatID)
		b.stateMu.Unlock()

		msg := fmt.Sprintf("✅ <b>Заявка #%d создана!</b>\nМаршрут: %s → %s\nДата: %s\n\nЯ проверю билеты в ближайшие 2 минуты и пришлю их вам, если они появятся в продаже.", id, req.From, req.To, req.Date)
		b.sendMessage(chatID, msg, nil)
	}
}

type InlineKeyboardButton struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

type ReplyMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

func (b *Bot) sendMessage(chatID int64, text string, markup *ReplyMarkup) {
	payload := map[string]interface{}{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}

	body, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", b.token)
	resp, err := b.client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err == nil {
		resp.Body.Close()
	}
}