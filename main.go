package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func main() {
	token := os.Getenv("TODOER_BOT_TOKEN")
	if token == "" {
		log.Fatal("TODOER_BOT_TOKEN is required")
	}

	api, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatalf("failed to create bot: %v", err)
	}
	log.Printf("authorized as @%s", api.Self.UserName)

	dbPath := os.Getenv("TODOER_DB_PATH")
	if dbPath == "" {
		dbPath = "tasks.db"
	}

	db, err := initDB(dbPath)
	if err != nil {
		log.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	bot := NewBot(api, db)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go bot.rm.Start(ctx)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	updates := api.GetUpdatesChan(u)

	for {
		select {
		case <-ctx.Done():
			log.Println("shutting down...")
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			bot.HandleUpdate(update)
		}
	}
}
