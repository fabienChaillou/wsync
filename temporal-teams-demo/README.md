# temporal-teams-demo

Démo d'une API multi-équipes sur Temporal avec :

- **un seul namespace** (`workflows`) pour toutes les équipes ;
- **une task queue partagée** (`default`) et une queue dédiée optionnelle (`heavy`) ;
- **un seul binaire worker**, dont la queue est choisie par `TASK_QUEUE` ;
- **un Workflow ID préfixé par l'équipe** (`team-a/deploy-prod`) : deux équipes peuvent utiliser le même ID ;
- **un search attribute `Team`** pour filtrer dans l'UI et lister par équipe dans l'API ;
- **un rate limit par équipe** dans l'API (token bucket) ;
- **une isolation garantie par l'API** : l'équipe vient de la clé API, jamais du client.

## Prérequis

- Go 1.22+ (routing `net/http` avec méthodes et `{id}`)
- [Temporal CLI](https://docs.temporal.io/cli) (`temporal`)

## Lancer

Dans 5 terminaux (ou tmux) :

```bash
make deps          # go mod tidy
make temporal      # serveur Temporal local + UI sur http://localhost:8233
make worker        # worker de la queue "default"
make worker-heavy  # worker de la queue "heavy"
make api           # API sur :8080
```

Puis :

```bash
chmod +x demo.sh && make demo
```

## Équipes de démo

| Clé API | Équipe | Task queue | Rate limit |
|---|---|---|---|
| `key-a` | team-a | default | 1 req/s, burst 3 |
| `key-b` | team-b | default | 1 req/s, burst 3 |
| `key-c` | team-c | heavy | 10 req/s, burst 20 |

Pour déplacer une équipe vers des workers dédiés, il suffit de changer `TaskQueue` dans `internal/api/teams.go` : le code des workflows ne bouge pas.

## Endpoints

| Méthode | Chemin | Rôle |
|---|---|---|
| POST | `/v2/deployments` | démarre un `DeployWorkflow` (`{"id","env","version"}`) |
| GET | `/v2/deployments[?status=Running]` | liste les workflows **de l'équipe** (via `Team=...`) |
| GET | `/v2/deployments/{id}` | statut Temporal + état métier (query `status`) |
| POST | `/v2/deployments/{id}/approve` | signal `approve` (`{"approved":true}`) |

## Dans l'UI

Namespace `workflows`, puis dans la barre de recherche :

```shell
Team = "team-a"
Team = "team-a" AND ExecutionStatus = "Running"
WorkflowId STARTS_WITH "team-b/"
```

Garde un favori par équipe, par exemple :
`http://localhost:8233/namespaces/workflows/workflows?query=Team%3D%22team-a%22`

## Arborescence

```shell
cmd/api        API HTTP : auth, rate limit, client Temporal (1 namespace)
cmd/worker     Worker unique, queue choisie par TASK_QUEUE
internal/shared      constantes, types, Team search attribute, préfixe d'ID
internal/workflows   DeployWorkflow (plan -> approbation -> apply -> notify)
internal/activities  activities simulées (sleep + heartbeat)
internal/api         handlers + config des équipes + rate limiters
```

## Pour aller plus loin

- Rate limiter dans Redis si l'API tourne sur plusieurs instances.
- Quota de workflows en cours par équipe (`CountWorkflow` avec `Team="x" AND ExecutionStatus="Running"`).
- Autoscaling des workers sur le backlog de la task queue (KEDA ou métriques `*_schedule_to_start_latency`).
