package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"Trainsales/internal/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	w := worker.NewWorker(5 * time.Second)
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
