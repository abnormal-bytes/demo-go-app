package main

import (
	"log"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/systems"
	"github.com/abnormal-bytes/demo-go-app/cmd/web/router"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	defer cfg.CloseDB()

	webServer := newServer(router.AppMux(cfg), cfg.Web)
	metaServer := newServer(router.MetaMux(cfg), cfg.Meta.ServerConfig)

	systems.NotReady()
	if err := run(webServer, metaServer); err != nil {
		log.Fatal(err)
	}
}
