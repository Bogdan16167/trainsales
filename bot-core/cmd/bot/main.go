package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"Trainsales/internal/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	onFound := func(req worker.Request, tickets []worker.FoundTicket) {
		log.Printf("[Чат %d] Найдены билеты по заявке #%d:", req.ChatID, req.ID)
		for _, t := range tickets {
			log.Printf("  Поезд %s (%s -> %s), класс %s, мест: %d, цена: %.2f %s",
				t.TrainNumber, t.DepartureMsk, t.ArrivalMsk, t.Class, t.Seats, t.Price, t.Currency)
		}
	}

	w := worker.NewWorker(5*time.Second, "http://127.0.0.1:8000", onFound)
	r := []worker.Request{
		{
			ID:             1,
			From:           "Москва",
			To:             "Санкт-Петербург",
			Date:           "2026-12-22",
			NumberOfPeople: 2,
		},
	}

	go w.Run(ctx)

	for _, req := range r {
		w.AddRequest(req)
	}
	<-ctx.Done()
}
