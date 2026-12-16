# Platform — API v2 (Huma + GORM + Temporal) et Worker

Première version à tester. Monorepo Go avec **3 modules** reliés par `go.work` :

```
platform/
├── go.work
├── shared/                     # module léger, SANS dépendance externe
│   ├── contracts/              # statuts, types d'action, patchs API⇄worker
│   └── workflows/              # catalogue : nom de workflow → task queue, inputs/outputs
├── api/
│   ├── cmd/api/main.go         # wiring (composition root)
│   ├── internal/
│   │   ├── config/             # variables d'environnement
│   │   ├── database/           # gorm.Open + AutoMigrate
│   │   ├── model/              # Base (UUID, created_at, updated_at, deleted_at) + 4 tables
│   │   ├── repository/         # Store[M] générique + implémentation GORM
│   │   ├── service/            # ActionService (DB + Temporal), sync des namespaces
│   │   ├── httpapi/            # handlers Huma : CRUD générique + workflows
│   │   ├── server/             # montage /v2 + fallback legacy
│   │   ├── legacy/             # proxy vers l'ancienne API + headers de dépréciation
│   │   └── testutil/           # SQLite en mémoire pour les tests
│   └── pkg/temporal/           # Registry (client par namespace) + Gateway (Start / Describe)
└── worker/
    ├── cmd/worker/main.go
    └── internal/
        ├── config/
        ├── app/                # 1 worker Temporal par (namespace × task queue)
        ├── workflows/          # implémentations des workflows du catalogue shared
        ├── activities/         # effets de bord, dépendent de ports (API, Executor)
        ├── apiclient/          # adaptateur HTTP vers /v2 (PATCH actions/workspaces, GET variables)
        └── executor/           # port d'exécution (Echo = factice, à remplacer par Terraform)
```

## Démarrer

```bash
# 1. Dépendances (à faire une fois par module)
make tidy

# 2. Tests (SQLite en mémoire + faux Temporal : pas besoin d'infra)
make test

# 3. Infra locale
docker compose up -d postgres
temporal server start-dev            # CLI Temporal, UI sur http://localhost:8233

# 4. Lancer
make run-api                          # http://localhost:8080/docs
make run-worker                       # dans un autre terminal
```

Scénario de bout en bout :

```bash
NS=$(curl -s -XPOST localhost:8080/v2/namespaces -H 'content-type: application/json' \
  -d '{"name":"default"}' | jq -r .id)
WS=$(curl -s -XPOST localhost:8080/v2/workspaces -H 'content-type: application/json' \
  -d "{\"name\":\"infra\",\"namespace_id\":\"$NS\"}" | jq -r .id)
curl -s -XPOST localhost:8080/v2/variables -H 'content-type: application/json' \
  -d "{\"workspace_id\":\"$WS\",\"key\":\"region\",\"value\":\"eu-west-3\"}"

# DB → Temporal : crée l'action et démarre RunActionWorkflow
ACTION=$(curl -s -XPOST localhost:8080/v2/workspaces/$WS/actions -H 'content-type: application/json' \
  -d '{"type":"plan"}')
WF=$(echo "$ACTION" | jq -r .workflow_id)

# Résultat / erreur du workflow
curl -s "localhost:8080/v2/workflows/$WF?namespace=default" | jq
# État mis à jour par le worker via l'API
curl -s localhost:8080/v2/actions/$(echo "$ACTION" | jq -r .id) | jq
```

> Démarrer le worker **après** avoir créé au moins un namespace (il lit la liste via l'API),
> ou fixer `WORKER_NAMESPACES=default`.

## Routes v2

| Méthode | Chemin | Rôle |
|---|---|---|
| GET/POST | `/v2/namespaces` | liste paginée / création (→ resync du registre Temporal) |
| GET/PATCH/DELETE | `/v2/namespaces/{id}` | |
| GET/POST | `/v2/workspaces` | |
| GET/PATCH/DELETE | `/v2/workspaces/{id}` | PATCH utilisé par le worker (status) |
| GET/POST | `/v2/variables`, GET/PATCH/DELETE `/v2/variables/{id}` | |
| GET | `/v2/actions`, GET/PATCH/DELETE `/v2/actions/{id}` | PATCH utilisé par le worker |
| GET | `/v2/workspaces/{id}/variables` | variables d'un workspace (worker) |
| GET | `/v2/workspaces/{id}/actions` | historique des actions |
| **POST** | `/v2/workspaces/{id}/actions` | **DB + Temporal** : crée l'action, démarre `RunActionWorkflow` → 202 |
| **GET** | `/v2/workflows/{workflow_id}?namespace=&run_id=` | **statut + résultat + erreur** Temporal |

Documentation OpenAPI générée : `/docs`, `/openapi.json`.

## Choix d'architecture

**Ports & adapters, sans framework DI.**
- Les handlers ne voient que des interfaces : `repository.Store[M]`, `temporal.Reader`, `httpapi.ActionRunner`.
- `cmd/api/main.go` est le seul endroit qui connaît GORM, le SDK Temporal et les implémentations.
- Résultat : les tests HTTP tournent avec SQLite en mémoire et un faux Temporal.

**Génériques là où ils évitent de la répétition, pas ailleurs.**
- `repository.Gorm[M]` : un seul repository pour les 4 tables.
- `httpapi.RegisterCRUD[M, C, U]` : 5 routes par ressource. Chaque ressource fournit
  2 fonctions : `New(C) M` pour la création et `Apply(*M, U)` pour le PATCH (`resources.go`).
- `httpapi.RegisterChildList[M]` : `/parents/{id}/children`.
- La logique métier (`ActionService`) reste du code normal, sans génériques.

**SOLID, concrètement.**
- *S* : repository = persistance, service = orchestration DB+Temporal, handler = HTTP, `toHTTPError` = mapping d'erreurs.
- *O* : la resynchronisation Temporal après mutation d'un namespace est un **décorateur**
  (`SyncingNamespaceStore`). Le CRUD générique n'a pas été modifié pour ça.
- *L/I* : `temporal.Starter` et `temporal.Reader` sont séparés. Le handler de statut ne peut pas démarrer de workflow.
- *D* : toutes les dépendances sont injectées par constructeur.

**`pkg/temporal` (côté API, sans workflow ni activity).**
- `Registry` : une connexion gRPC, un client par namespace, via `client.NewClientFromExisting`.
  Il est alimenté par la table `namespaces` : au démarrage, après chaque POST/PATCH/DELETE,
  puis toutes les `NAMESPACE_SYNC_INTERVAL` (utile avec plusieurs réplicas).
- `Gateway` : `Start` démarre un workflow par son **nom** (il vient de `shared/workflows`).
  `Describe` lit statut, résultat et erreur, sans bloquer si le workflow tourne encore.

**`shared`** est le contrat entre les deux applications :
- noms de workflows, task queues, types d'entrée/sortie, statuts, patchs.
- Aucune dépendance externe : le module peut être importé partout sans tirer Temporal ou GORM.
- Un test du worker vérifie que **chaque workflow déclaré dans `shared` a une implémentation**.

## Architecture du worker

```
 Temporal ──(task queue "actions")──▶ RunActionWorkflow
                                         │ UpdateAction(running)      ─┐
                                         │ UpdateWorkspace(busy)       │ activities
                                         │ Execute ── ListVariables ───┤──▶ apiclient ──▶ API /v2
                                         │            Executor.Run     │
                                         │ UpdateAction(succeeded|failed)
                                         └ UpdateWorkspace(idle|errored)┘
 Temporal ──(task queue "maintenance")─▶ CleanupWorkspaceWorkflow
```

- **Le worker n'a pas accès à la DB** : il passe toujours par l'API. Il n'y a qu'un seul propriétaire du schéma.
- Les valeurs des variables sont lues **dans l'activity**, donc elles ne sont jamais dans l'historique Temporal.
- Deux politiques de retry :
  - appels API : retentés, sauf les erreurs 4xx, marquées non-retryable ;
  - `Execute` : **jamais retenté**, pour ne pas rejouer un apply tout seul.
- Les mises à jour finales passent par un `DisconnectedContext`, donc elles partent même si le workflow est annulé.
- `app.Run` crée un worker par couple (namespace × task queue), à partir de `shared.ByTaskQueue()`.

## Stratégie de migration vers `/v2`

Pattern **strangler fig** : la v2 et l'ancienne API tournent dans le même binaire, derrière le même port.

1. **Cohabitation**.
   - `/v2/*` est servi par Huma.
   - Tout le reste part vers l'ancienne API via `LEGACY_UPSTREAM_URL`, en reverse proxy.
   - Les réponses legacy portent `Deprecation: true`, `Sunset: <LEGACY_SUNSET>` et
     `Link: </docs>; rel="successor-version"` (`internal/legacy`).
   - Les clients ne changent pas d'URL de base.
2. **Migration route par route**.
   - On porte un groupe de routes en v2, avec ses tests `humatest`.
   - On bascule les consommateurs, en commençant par le worker (`API_BASE_URL=.../v2`).
3. **Observer**.
   - Logs / métriques sur le handler legacy pour voir qui l'appelle encore.
4. **Retrait**.
   - À la date `Sunset`, on retire `LEGACY_UPSTREAM_URL`. Le reste répond 404 (ou 410 si vous préférez).
5. **Après**.
   - Une future v3 s'ajoute avec un nouveau `huma.NewGroup(api, "/v3")` dans `server.MountV2`/`MountV3`.

Si l'ancienne API est du code Go dans le même repo plutôt qu'un service séparé :
- passer son `http.Handler` à `server.New(deps, legacy.Deprecated(oldHandler, sunset, "/docs"))` ;
- pas de proxy dans ce cas.

## Configuration

| API | défaut |
|---|---|
| `HTTP_ADDR` | `:8080` |
| `DATABASE_DSN` | `host=localhost user=postgres password=postgres dbname=platform port=5432 sslmode=disable` |
| `AUTO_MIGRATE` | `true` |
| `TEMPORAL_HOSTPORT` | `localhost:7233` |
| `TEMPORAL_DEFAULT_NAMESPACE` | `default` (connexion racine) |
| `NAMESPACE_SYNC_INTERVAL` | `1m` |
| `LEGACY_UPSTREAM_URL` | vide (pas de proxy) |
| `LEGACY_SUNSET` | vide (RFC3339, ex. `2027-06-30T00:00:00Z`) |

| Worker | défaut |
|---|---|
| `API_BASE_URL` | `http://localhost:8080/v2` |
| `API_TOKEN` | vide |
| `TEMPORAL_HOSTPORT` | `localhost:7233` |
| `WORKER_NAMESPACES` | vide → lus via `GET /v2/namespaces` |

## Points ouverts (à valider / corriger)

- **Secrets** : `Variable.Value` est renvoyée en clair, même si `sensitive=true`. Il faut la masquer
  dans les réponses publiques et prévoir une route ou un scope réservé au worker.
- **Auth** : aucune. Le worker envoie déjà `Authorization: Bearer $API_TOKEN` si la variable est fixée.
- **Migrations** : `AutoMigrate` convient en dev. En prod, préférer des migrations versionnées (goose, atlas, golang-migrate).
- **Soft delete + unique** : un namespace supprimé bloque la recréation du même nom.
  Solution possible : un index unique partiel `WHERE deleted_at IS NULL`.
- **Nouveaux namespaces côté worker** : ils ne sont pris en compte qu'au redémarrage.
  Un rechargement périodique est possible.
- **Idempotence** : le workflow ID est `action-<uuid>`, donc un seul workflow par action.
  Si deux actions tournent en parallèle sur le même workspace, il faut un verrou
  (refuser si `status=busy`, ou un workflow "par workspace" avec signal).
