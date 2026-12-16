package main

import (
	"log"
	"net/http"
	"os"

	"go.temporal.io/sdk/client"

	"example.com/temporal-teams-demo/internal/api"
	"example.com/temporal-teams-demo/internal/shared"
)

func main() {
	// Un seul client, un seul namespace, quelle que soit l'équipe.
	c, err := client.Dial(client.Options{
		HostPort:  getenv("TEMPORAL_ADDRESS", "localhost:7233"),
		Namespace: shared.Namespace,
	})
	if err != nil {
		log.Fatalln("temporal dial:", err)
	}
	defer c.Close()

	addr := getenv("ADDR", ":8080")
	log.Printf("api listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, api.NewServer(c).Routes()))
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
