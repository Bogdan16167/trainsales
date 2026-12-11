package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var mskZone = time.FixedZone("MSK", 3*60*60)

type OnFoundFunc func(req Request, tickets []FoundTicket) error

type RequestStore interface {
	Add(req Request) (int, error)
	Delete(id int) (bool, error)
	GetAll() ([]Request, error)
	GetByChatID(chatID int64) ([]Request, error)
}

type Worker struct {
	interval       time.Duration
	parserURL      string
	maxConcurrency int
	client         *http.Client
	store          RequestStore
	onFound        OnFoundFunc
}

type Request struct {
	ID             int     `json:"id"`
	ChatID         int64   `json:"chat_id"`
	From           string  `json:"from"`
	To             string  `json:"to"`
	Date           string  `json:"date"`
	NumberOfPeople int     `json:"number_of_people"`
	Class          string  `json:"class,omitempty"`     // "" = любой класс
	MaxPrice       float64 `json:"max_price,omitempty"` // 0 = без лимита
}

type APIResponse struct {
	Trains []Train `json:"trains"`
}

type Train struct {
	Number       string                 `json:"number"`
	DepartureMsk string                 `json:"departure_msk"`
	ArrivalMsk   string                 `json:"arrival_msk"`
	FromStation  string                 `json:"from_station"`
	ToStation    string                 `json:"to_station"`
	Tickets      map[string]TicketClass `json:"tickets"`
}

type TicketClass struct {
	Type  string `json:"type"`
	Seats int    `json:"seats"`
	Price struct {
		Value    float64 `json:"value"`
		Currency string  `json:"currency"`
	} `json:"price"`
}

type FoundTicket struct {
	TrainNumber  string  `json:"train_number"`
	DepartureMsk string  `json:"departure_msk"`
	ArrivalMsk   string  `json:"arrival_msk"`
	FromStation  string  `json:"from_station"`
	ToStation    string  `json:"to_station"`
	Class        string  `json:"class"`
	Seats        int     `json:"seats"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency"`
}

func NewWorker(
	interval time.Duration,
	parserURL string,
	maxConcurrency int,
	store RequestStore,
	onFound OnFoundFunc,
) *Worker {
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	return &Worker{
		interval:       interval,
		parserURL:      parserURL,
		maxConcurrency: maxConcurrency,
		client:         &http.Client{Timeout: 180 * time.Second},
		store:          store,
		onFound:        onFound,
	}
}

func (w *Worker) AddRequest(req Request) (int, error) {
	id, err := w.store.Add(req)
	if err != nil {
		return 0, err
	}
	log.Printf("[Заявка %d] Сохранена в БД: %s -> %s на %s (%d чел.)",
		id, req.From, req.To, req.Date, req.NumberOfPeople)
	return id, nil
}

func (w *Worker) RemoveRequest(id int) (bool, error) {
	return w.store.Delete(id)
}

func (w *Worker) GetUserRequests(chatID int64) ([]Request, error) {
	return w.store.GetByChatID(chatID)
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	log.Println("Воркер запущен. Интервал:", w.interval)

	for {
		select {
		case <-ctx.Done():
			log.Println("Получен сигнал остановки, выключаю воркер...")
			return
		case <-ticker.C:
			w.checkAll(ctx)
		}
	}
}

func (w *Worker) checkAll(ctx context.Context) {
	requests, err := w.store.GetAll()
	if err != nil {
		log.Printf("Ошибка чтения заявок из БД: %v", err)
		return
	}
	if len(requests) == 0 {
		log.Println("Нет запросов для проверки.")
		return
	}

	todayMSK := time.Now().In(mskZone).Format("2006-01-02")
	sem := make(chan struct{}, w.maxConcurrency)
	var wg sync.WaitGroup

loop:
	for _, req := range requests {
		if req.Date < todayMSK {
			deleted, err := w.store.Delete(req.ID)
			if err != nil {
				log.Printf("[Заявка %d] Ошибка удаления просроченной заявки: %v", req.ID, err)
			} else if deleted {
				log.Printf("[Заявка %d] Дата поездки (%s) прошла — заявка удалена из БД.", req.ID, req.Date)
			}
			continue
		}

		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break loop
		}

		wg.Add(1)
		go func(req Request) {
			defer wg.Done()
			defer func() { <-sem }()

			log.Printf("[Заявка %d] Проверяю: %s -> %s на %s (%d чел.)",
				req.ID, req.From, req.To, req.Date, req.NumberOfPeople)

			tickets := w.checkTicket(ctx, req)
			if len(tickets) == 0 {
				return
			}

			if w.onFound != nil {
				if err := w.onFound(req, tickets); err != nil {
					log.Printf("[Заявка %d] Не удалось отправить уведомление (оставляю в БД до следующей проверки): %v", req.ID, err)
					return
				}
			}

			deleted, err := w.store.Delete(req.ID)
			if err != nil {
				log.Printf("[Заявка %d] Ошибка удаления из БД: %v", req.ID, err)
				return
			}

			if deleted {
				log.Printf("[Заявка %d] Найдено вариантов: %d, заявка закрыта.", req.ID, len(tickets))
			}
		}(req)
	}

	wg.Wait()
}

func (w *Worker) checkTicket(ctx context.Context, req Request) []FoundTicket {
	params := url.Values{}
	params.Add("from_city", req.From)
	params.Add("to_city", req.To)
	params.Add("date", req.Date)

	fullURL := w.parserURL + "/tickets?" + params.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		log.Printf("[Заявка %d] Ошибка сборки запроса: %v", req.ID, err)
		return nil
	}

	resp, err := w.client.Do(httpReq)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("[Заявка %d] Ошибка запроса к парсеру: %v", req.ID, err)
		}
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[Заявка %d] Парсер вернул статус %d", req.ID, resp.StatusCode)
		return nil
	}

	var data APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		log.Printf("[Заявка %d] Ошибка разбора JSON: %v", req.ID, err)
		return nil
	}

	var found []FoundTicket
	for _, train := range data.Trains {
		for className, info := range train.Tickets {
			if info.Seats < req.NumberOfPeople {
				continue
			}
			if req.Class != "" && !strings.EqualFold(className, req.Class) {
				continue
			}
			if req.MaxPrice > 0 && info.Price.Value > req.MaxPrice {
				continue
			}

			found = append(found, FoundTicket{
				TrainNumber:  train.Number,
				DepartureMsk: train.DepartureMsk,
				ArrivalMsk:   train.ArrivalMsk,
				FromStation:  train.FromStation,
				ToStation:    train.ToStation,
				Class:        className,
				Seats:        info.Seats,
				Price:        info.Price.Value,
				Currency:     info.Price.Currency,
			})
		}
	}

	return found
}
