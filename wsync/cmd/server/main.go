package main

import (
	"log"
	"net/http"
	"os"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"go.temporal.io/sdk/client"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"example.com/wsync/internal/adapters"
	"example.com/wsync/internal/contracts"
	"example.com/wsync/internal/httpapi"
	"example.com/wsync/internal/wsync"
)

// main est le seul endroit qui assemble les implémentations concrètes.
func main() {
	db, err := gorm.Open(postgres.Open(os.Getenv("DATABASE_DSN")), &gorm.Config{})
	if err != nil {
		log.Fatal(err)
	}
	tc, err := client.Dial(client.Options{HostPort: os.Getenv("TEMPORAL_HOSTPORT")})
	if err != nil {
		log.Fatal(err)
	}
	defer tc.Close()

	temporalWf := &adapters.TemporalWorkflows{Client: tc, TaskQueue: contracts.TaskQueue}
	svc := &wsync.Service{
		Repo:       &adapters.GormWorkspaceRepo{DB: db},
		Workflows:  temporalWf,
		Operations: temporalWf,
	}

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Workspace API", "1.0.0"))
	httpapi.RegisterUpdate(api, svc)
	httpapi.RegisterGetOperation(api, svc)

	log.Fatal(http.ListenAndServe(":8080", mux))
}
