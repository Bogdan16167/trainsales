package main

import (
	"Trainsales/internal/api"
	"Trainsales/internal/notify"
	"Trainsales/internal/storage"
	"Trainsales/internal/worker"
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var onFound worker.OnFoundFunc
	if token := os.Getenv("TELEGRAM_BOT_TOKEN"); token != "" {
		tg := notify.NewTelegram(token)
		onFound = tg.Notify
		log.Println("Уведомления: Telegram Bot API")
	} else {
		log.Println("TELEGRAM_BOT_TOKEN не задан — уведомления будут выводиться только в консоль")
		onFound = func(req worker.Request, tickets []worker.FoundTicket) {
			log.Printf("[Чат %d] Найдены билеты по заявке #%d:", req.ChatID, req.ID)
			for _, t := range tickets {
				log.Printf("  Поезд %s (%s -> %s), класс %s, мест: %d, цена: %.2f %s",
					t.TrainNumber, t.DepartureMsk, t.ArrivalMsk, t.Class, t.Seats, t.Price, t.Currency)
			}
		}
	}

	store, err := storage.NewSQLite("tickets.db")
	if err != nil {
		log.Fatalf("Не удалось открыть БД: %v", err)
	}
	defer store.Close()

	w := worker.NewWorker(2*time.Minute, "http://127.0.0.1:8000", store, onFound)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.Run(ctx)
	}()

	srv := api.NewServer(":8080", w)
	go func() {
		log.Println("HTTP API запущен на http://127.0.0.1:8080")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Ошибка HTTP-сервера: %v", err)
			stop()
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Ошибка остановки HTTP-сервера: %v", err)
	}

	wg.Wait()
	log.Println("Сервис полностью остановлен.")
}
