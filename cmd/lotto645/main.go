package main

import (
	"context"
	"log"

	"github.com/chigaji/lotto645_god_mode_system/internal/engine"
)

func main() {
	cfg := engine.ParseConfig()
	if err := engine.Run(context.Background(), cfg); err != nil {
		log.Fatal(err)
	}
}
