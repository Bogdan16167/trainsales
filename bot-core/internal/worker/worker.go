package worker

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type Worker struct {
	interval time.Duration
	requests []Request
	addCh    chan Request
}

type Request struct {
	To             string
	Date           string
	From           string
	NumberOfPeople int
	ID             int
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

func NewWorker(interval time.Duration) *Worker {
	return &Worker{
		interval: interval,
		requests: make([]Request, 0),
		addCh:    make(chan Request),
	}
}

func (w *Worker) AddRequest(req Request) {
	w.addCh <- req
}

func (w *Worker) RemoveRequest(id int) {
	for i, req := range w.requests {
		if req.ID == id {
			w.requests = append(w.requests[:i], w.requests[i+1:]...)
			return
		}
	}
}

func (w *Worker) Run(ctx context.Context) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	ticker := time.NewTicker(w.interval)
	removeList := []Request{}
	defer ticker.Stop()

	log.Println("Воркер запущен. Интервал:", w.interval)

	for {
		select {
		case <-ctx.Done():
			//Ctrl+C
			log.Println("Получен сигнал остановки, выключаю воркер...")
			return
		case <-ticker.C:
			// Срабатывает каждый раз, когда проходит interval
			if len(w.requests) == 0 {
				log.Println("Нет запросов для проверки.")
				continue
			}
			for _, req := range w.requests {
				wg.Add(1)
				go func(req Request) {
					defer wg.Done()
					log.Printf("Проверяю: %s на %s (%d чел.)", req.To, req.Date, req.NumberOfPeople)
					if checkTicket(req) {
						log.Printf("Билеты найдены! %s на %s (%d чел.)", req.To, req.Date, req.NumberOfPeople)
						mu.Lock()
						removeList = append(removeList, req)
						mu.Unlock()
					}
				}(req)
			}
			wg.Wait()
			for _, req := range removeList {
				log.Printf("Удаляю запрос: %s на %s (%d чел.)", req.To, req.Date, req.NumberOfPeople)
				w.RemoveRequest(req.ID)
			}
			removeList = []Request{}
		case newreq := <-w.addCh:
			log.Printf("Добавлен новый запрос: %s на %s (%d чел.)", newreq.To, newreq.Date, newreq.NumberOfPeople)
			w.requests = append(w.requests, newreq)
		}
	}
}

func checkTicket(req Request) bool {
	params := url.Values{}
	params.Add("from_city", req.From)
	params.Add("to_city", req.To)
	params.Add("date", req.Date)

	fullURL := "http://127.0.0.1:8000/tickets?" + params.Encode()

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Get(fullURL)
	if err != nil {
		log.Printf("[Заявка %d] Ошибка запроса к парсеру: %v", req.ID, err)
		return false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[Заявка %d] Парсер вернул статус %d", req.ID, resp.StatusCode)
		return false
	}

	var data APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		log.Printf("[Заявка %d] Ошибка разбора JSON: %v", req.ID, err)
		return false
	}

	for _, train := range data.Trains {
		for className, info := range train.Tickets {
			if info.Seats >= req.NumberOfPeople {
				log.Printf(
					"[Заявка %d] Найдены билеты! Поезд %s (%s), класс %s, мест: %d, цена: %.2f %s",
					req.ID, train.Number, train.DepartureMsk, className, info.Seats, info.Price.Value, info.Price.Currency,
				)
				return true
			}
		}
	}

	return false
}
