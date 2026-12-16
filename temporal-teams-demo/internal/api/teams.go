package api

import (
	"sync"

	"golang.org/x/time/rate"

	"example.com/temporal-teams-demo/internal/shared"
)

// Team décrit une équipe cliente de l'API.
type Team struct {
	Name string
	// Rate limit propre à l'équipe : remplace les limites RPS par namespace.
	RPS   rate.Limit
	Burst int
	// Task queue dédiée (vide = queue par défaut).
	TaskQueue string
}

// Config de démo : clé API -> équipe. En vrai : base de données, Vault, OIDC...
var demoTeams = map[string]Team{
	"key-a": {Name: "team-a", RPS: 1, Burst: 3},
	"key-b": {Name: "team-b", RPS: 1, Burst: 3},
	// team-c consomme beaucoup : workers dédiés et limite plus haute.
	"key-c": {Name: "team-c", RPS: 10, Burst: 20, TaskQueue: shared.HeavyTaskQueue},
}

func (t Team) Queue() string {
	if t.TaskQueue != "" {
		return t.TaskQueue
	}
	return shared.DefaultTaskQueue
}

// limiters : un token bucket par équipe, créé à la demande.
type limiters struct {
	mu sync.Mutex
	m  map[string]*rate.Limiter
}

func newLimiters() *limiters {
	return &limiters{m: map[string]*rate.Limiter{}}
}

func (l *limiters) allow(t Team) bool {
	l.mu.Lock()
	lim, ok := l.m[t.Name]
	if !ok {
		lim = rate.NewLimiter(t.RPS, t.Burst)
		l.m[t.Name] = lim
	}
	l.mu.Unlock()
	return lim.Allow()
}
