package api

// NOTE: This file implements a bunch of websocket handlers for the frontend.

import (
	"net/http"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

var (
	connectionUpgrader = websocket.Upgrader{}
)

func (s *WebServer) StreamLogs(w http.ResponseWriter, r *http.Request) {
	conn, err := connectionUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Warn().Err(err).Msg("could not upgrade the connection for websocket")
		return
	}

	defer conn.Close()
}
