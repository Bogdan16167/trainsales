package notify

import (
	"Trainsales/internal/worker"
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type TelegramNotifier struct {
	token  string
	client *http.Client
}

type sendMessagePayload struct {
	ChatID    int64  `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode"`
}

func NewTelegram(token string) *TelegramNotifier {
	return &TelegramNotifier{
		token:  token,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (t *TelegramNotifier) Notify(req worker.Request, tickets []worker.FoundTicket) {
	payload := sendMessagePayload{
		ChatID:    req.ChatID,
		Text:      formatMessage(req, tickets),
		ParseMode: "HTML",
	}

	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[Telegram] Ошибка сборки JSON для заявки #%d: %v", req.ID, err)
		return
	}

	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", t.token)
	resp, err := t.client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		log.Printf("[Telegram] Ошибка отправки в чат %d (заявка #%d): %v", req.ChatID, req.ID, err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		log.Printf("[Telegram] API вернул статус %d для чата %d: %s", resp.StatusCode, req.ChatID, string(respBody))
		return
	}

	log.Printf("[Telegram] Уведомление по заявке #%d отправлено в чат %d", req.ID, req.ChatID)
}

func formatMessage(req worker.Request, tickets []worker.FoundTicket) string {
	var b strings.Builder

	fmt.Fprintf(&b, "🚆 <b>Найдены билеты!</b>\n")
	fmt.Fprintf(&b, "<b>Маршрут:</b> %s → %s\n", html.EscapeString(req.From), html.EscapeString(req.To))
	fmt.Fprintf(&b, "<b>Дата:</b> %s | <b>Пассажиров:</b> %d\n\n", html.EscapeString(req.Date), req.NumberOfPeople)

	const maxShown = 10
	limit := len(tickets)
	if limit > maxShown {
		limit = maxShown
	}

	for _, ticket := range tickets[:limit] {
		fmt.Fprintf(
			&b,
			"• <b>Поезд %s</b> (%s → %s)\n  %s — мест: %d, цена: <b>%.0f %s</b>\n",
			html.EscapeString(ticket.TrainNumber),
			html.EscapeString(ticket.DepartureMsk),
			html.EscapeString(ticket.ArrivalMsk),
			html.EscapeString(formatClass(ticket.Class)),
			ticket.Seats,
			ticket.Price,
			html.EscapeString(ticket.Currency),
		)
	}

	if len(tickets) > maxShown {
		fmt.Fprintf(&b, "\n<i>…и ещё %d вариантов</i>", len(tickets)-maxShown)
	}

	return b.String()
}

func formatClass(class string) string {
	switch strings.ToLower(class) {
	case "platzkarte":
		return "Плацкарт"
	case "compartment":
		return "Купе"
	case "sitting":
		return "Сидячий"
	case "lux", "suite":
		return "СВ / Люкс"
	default:
		return class
	}
}
