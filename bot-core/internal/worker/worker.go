package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type OnFoundFunc func(req Request, tickets []FoundTicket)

type RequestStore interface {
	Add(req Request) (int, error)
	Delete(id int) (bool, error)
	GetAll() ([]Request, error)
	GetByChatID(chatID int64) ([]Request, error)
}

type Worker struct {
	interval  time.Duration
	parserURL string
	client    *http.Client
	store     RequestStore
	onFound   OnFoundFunc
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

func NewWorker(interval time.Duration, parserURL string, store RequestStore, onFound OnFoundFunc) *Worker {
	return &Worker{
		interval:  interval,
		parserURL: parserURL,
		client:    &http.Client{Timeout: 90 * time.Second},
		store:     store,
		onFound:   onFound,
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

	var wg sync.WaitGroup
	for _, req := range requests {
		wg.Add(1)
		go func(req Request) {
			defer wg.Done()

			log.Printf("[Заявка %d] Проверяю: %s -> %s на %s (%d чел.)",
				req.ID, req.From, req.To, req.Date, req.NumberOfPeople)

			tickets := w.checkTicket(ctx, req)
			if len(tickets) == 0 {
				return
			}

			deleted, err := w.store.Delete(req.ID)
			if err != nil {
				log.Printf("[Заявка %d] Ошибка удаления из БД: %v", req.ID, err)
				return
			}
			if deleted {
				log.Printf("[Заявка %d] Найдено вариантов: %d, заявка закрыта.", req.ID, len(tickets))
				if w.onFound != nil {
					w.onFound(req, tickets)
				}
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
			if req.Class != "" && className != req.Class {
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
