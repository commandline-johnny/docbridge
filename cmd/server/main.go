package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/commandline-johnny/docbridge/internal/converter"
	"github.com/commandline-johnny/docbridge/internal/handler"
	"github.com/commandline-johnny/docbridge/internal/web"
)

func main() {
	port := envStr("PORT", "8080")
	maxFileMB := envInt("MAX_FILE_MB", 50)
	timeoutSec := envInt("CONVERT_TIMEOUT_SEC", 60)

	conv := converter.New(time.Duration(timeoutSec) * time.Second)

	mux := http.NewServeMux()
	mux.Handle("GET /health", http.HandlerFunc(handler.Health))
	mux.Handle("POST /convert", handler.NewConvertHandler(conv, int64(maxFileMB)))
	mux.Handle("/", http.FileServer(web.FS()))

	addr := ":" + port
	log.Printf("docbridge listening on %s (max %dMB, timeout %ds)", addr, maxFileMB, timeoutSec)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
		log.Printf("warning: invalid %s value, using default %d", key, def)
	}
	return def
}
