package main

import (
	"log"

	"github.com/yusufnuru/distributed_log_service/internal/server"
)

func main() {
	srv := server.NewHTTPServer(":8080")
	log.Fatal(srv.ListenAndServe())
}
