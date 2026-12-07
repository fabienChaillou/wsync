package main

import (
	"log"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"example.com/wsync/internal/contracts"
	"example.com/wsync/internal/workflows"
)

func main() {
	tc, err := client.Dial(client.Options{HostPort: os.Getenv("TEMPORAL_HOSTPORT")})
	if err != nil {
		log.Fatal(err)
	}
	defer tc.Close()

	w := worker.New(tc, contracts.TaskQueue, worker.Options{})
	workflows.Register(w, &workflows.Activities{BaseDir: os.Getenv("WORKSPACES_DIR")})

	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Fatal(err)
	}
}
