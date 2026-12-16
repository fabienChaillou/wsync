# Temporal : les composants principaux et des exemples avec le SDK Go

> Guide pratique : ce que fait chaque brique de Temporal, quand l'utiliser, et un exemple minimal avec le SDK Go (`go.temporal.io/sdk`).

---

## Sommaire

1. [Vue d'ensemble](#1-vue-densemble)
2. [Temporal Service (cluster)](#2-temporal-service-cluster)
3. [Namespace](#3-namespace)
4. [Workflow](#4-workflow)
5. [Activity](#5-activity)
6. [Task Queue](#6-task-queue)
7. [Worker](#7-worker)
8. [Client](#8-client)
9. [Signals, Queries et Updates](#9-signals-queries-et-updates)
10. [Timers et Selector](#10-timers-et-selector)
11. [Child Workflows](#11-child-workflows)
12. [Continue-As-New](#12-continue-as-new)
13. [Retry Policies et timeouts](#13-retry-policies-et-timeouts)
14. [Schedules](#14-schedules)
15. [Search Attributes](#15-search-attributes)
16. [Versioning (évolution du code)](#16-versioning-évolution-du-code)
17. [Tests](#17-tests)
18. [Règles de déterminisme : l'aide-mémoire](#18-règles-de-déterminisme--laide-mémoire)
19. [Structure de projet conseillée](#19-structure-de-projet-conseillée)

---

## 1. Vue d'ensemble

Temporal est un moteur d'**exécution durable** : ton code de workflow est rejoué à partir d'un historique d'événements, ce qui lui permet de survivre aux crashs, redéploiements et pannes réseau sans perdre son état.

```
            ┌───────────────────────────────────────────────┐
            │              Temporal Service                  │
            │  ┌──────────── Namespace "prod" ────────────┐  │
 Client ───►│  │  Task Queue "orders"   Task Queue "mail" │  │
 (start,    │  │   ▲      │               ▲      │        │  │
 signal,    │  │   │ poll │ tasks         │ poll │ tasks  │  │
 query)     │  └───┼──────┼───────────────┼──────┼────────┘  │
            └──────┼──────┼───────────────┼──────┼───────────┘
                   │      ▼               │      ▼
              ┌────┴─────────┐       ┌────┴─────────┐
              │  Worker A    │       │  Worker B    │
              │ Workflows +  │       │ Activities   │
              │ Activities   │       │ (envoi mail) │
              └──────────────┘       └──────────────┘
```

| Composant | Rôle en une phrase |
|---|---|
| **Temporal Service** | Le serveur qui stocke l'historique et distribue les tâches. N'exécute jamais ton code. |
| **Namespace** | Unité d'isolation (multi-tenant) : workflows, rétention, droits. |
| **Workflow** | Orchestration **déterministe** et durable de ta logique métier. |
| **Activity** | Code « normal » avec effets de bord (I/O, API, DB). Peut échouer et être réessayé. |
| **Task Queue** | File nommée qui relie le serveur aux workers capables de traiter un type de travail. |
| **Worker** | Ton process qui poll une Task Queue et exécute workflows et activities. |
| **Client** | API pour démarrer, signaler, interroger ou annuler des workflows. |

Installation :

```bash
go get go.temporal.io/sdk

# Serveur de dev local (UI sur http://localhost:8233)
temporal server start-dev
```

---

## 2. Temporal Service (cluster)

Le service se compose de plusieurs rôles internes : **Frontend** (gRPC API), **History** (état et historique des workflows), **Matching** (gestion des task queues) et **Worker interne** (tâches système). Il s'appuie sur une base de persistance (PostgreSQL, MySQL, Cassandra ou SQLite en dev) et, en option, sur Elasticsearch/OpenSearch pour la visibilité avancée.

Point clé : **le serveur n'exécute jamais ton code**. Il enregistre des événements (`WorkflowExecutionStarted`, `ActivityTaskScheduled`, `ActivityTaskCompleted`, …) et place des tâches dans des task queues. Ce sont tes workers qui exécutent.

Options de déploiement :
- `temporal server start-dev` : dev local, tout en mémoire ou sur SQLite.
- Helm chart / docker-compose : self-hosted.
- Temporal Cloud : managé.

---

## 3. Namespace

Un **namespace** isole un ensemble de workflows. Chaque namespace a :
- sa **durée de rétention** de l'historique des workflows terminés ;
- ses propres Workflow IDs (un même ID peut exister dans deux namespaces) ;
- ses propres droits d'accès (dans Temporal Cloud ou avec un authorizer custom) ;
- ses search attributes custom.

**Quand en créer un ?** Généralement un par environnement (`dev`, `staging`, `prod`) et/ou par équipe ou domaine métier. Le namespace `default` existe en dev.

```bash
temporal operator namespace create --namespace payments --retention 72h
temporal operator namespace list
```

En Go, le namespace se choisit à la connexion du client :

```go
c, err := client.Dial(client.Options{
    HostPort:  "localhost:7233",
    Namespace: "payments",
})
```

---

## 4. Workflow

Un **workflow** est une fonction Go qui orchestre des activities, des timers, des signaux, etc. Son état est reconstruit par **replay** de l'historique : le code doit donc être **déterministe** (mêmes entrées et même historique donnent les mêmes commandes).

Concepts :
- **Workflow Type** : le nom de la fonction enregistrée (ex. `OrderWorkflow`).
- **Workflow ID** : identifiant métier choisi par toi (ex. `order-1234`). Unique parmi les workflows *ouverts* d'un namespace, ce qui permet la déduplication.
- **Run ID** : UUID d'une exécution précise (change à chaque Continue-As-New ou retry de workflow).

Signature : premier paramètre `workflow.Context`, retour `(T, error)` ou `error`.

```go
package app

import (
    "time"

    "go.temporal.io/sdk/workflow"
)

type OrderInput struct {
    OrderID string
    Amount  int64
}

func OrderWorkflow(ctx workflow.Context, in OrderInput) (string, error) {
    logger := workflow.GetLogger(ctx)
    logger.Info("Order workflow started", "orderID", in.OrderID)

    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
        StartToCloseTimeout: 30 * time.Second,
    })

    var a *Activities // nil pointer : sert juste à référencer les méthodes

    var paymentID string
    if err := workflow.ExecuteActivity(ctx, a.ChargeCard, in.OrderID, in.Amount).Get(ctx, &paymentID); err != nil {
        return "", err
    }

    if err := workflow.ExecuteActivity(ctx, a.SendConfirmation, in.OrderID).Get(ctx, nil); err != nil {
        return "", err
    }

    return paymentID, nil
}
```

**Interdits dans un workflow** (voir [§18](#18-règles-de-déterminisme--laide-mémoire)) : `time.Now()`, `time.Sleep()`, goroutines natives, `rand`, I/O réseau ou disque, itération sur une `map` sans tri.

---

## 5. Activity

Une **activity** contient le code non déterministe : appels HTTP, base de données, Terraform, envoi d'e-mails… Elle s'exécute **au moins une fois** (at-least-once) : elle doit donc être **idempotente** autant que possible.

Bonne pratique : regrouper les activities dans une struct qui porte les dépendances (client DB, client HTTP…).

```go
package app

import (
    "context"
    "fmt"

    "go.temporal.io/sdk/activity"
    "go.temporal.io/sdk/temporal"
)

type Activities struct {
    Payments PaymentClient
    Mailer   Mailer
}

func (a *Activities) ChargeCard(ctx context.Context, orderID string, amount int64) (string, error) {
    logger := activity.GetLogger(ctx)
    logger.Info("Charging card", "orderID", orderID)

    // Clé d'idempotence = orderID, pour qu'un retry ne débite pas deux fois
    id, err := a.Payments.Charge(ctx, orderID, amount)
    if err != nil {
        if isCardDeclined(err) {
            // Erreur métier : inutile de réessayer
            return "", temporal.NewNonRetryableApplicationError("card declined", "CardDeclined", err)
        }
        return "", fmt.Errorf("charge failed: %w", err) // sera réessayée
    }
    return id, nil
}

func (a *Activities) SendConfirmation(ctx context.Context, orderID string) error {
    return a.Mailer.Send(ctx, orderID)
}
```

### Heartbeat pour les activities longues

```go
func (a *Activities) ProcessBigFile(ctx context.Context, path string) error {
    start := 0
    // Reprise après un retry : on récupère la progression du dernier heartbeat
    if activity.HasHeartbeatDetails(ctx) {
        _ = activity.GetHeartbeatDetails(ctx, &start)
    }
    for i := start; i < 10_000; i++ {
        if err := ctx.Err(); err != nil {
            return err // annulation ou timeout
        }
        processLine(i)
        activity.RecordHeartbeat(ctx, i)
    }
    return nil
}
```

Côté workflow, configure `HeartbeatTimeout` pour que le serveur détecte un worker mort rapidement :

```go
ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
    StartToCloseTimeout: 2 * time.Hour,
    HeartbeatTimeout:    30 * time.Second,
})
```

---

## 6. Task Queue

Une **task queue** est une file nommée, créée à la volée (pas de déclaration préalable). Elle sert à :
- **router** le travail : le client démarre un workflow *sur* une task queue, et seuls les workers qui pollent cette queue le traiteront ;
- **répartir la charge** : plusieurs workers sur la même queue se partagent les tâches ;
- **isoler** des types de travail : ressources spécifiques (GPU, accès réseau particulier, rate-limit d'une API tierce).

Deux types de tâches circulent dans une même queue : *workflow tasks* et *activity tasks*.

Règle importante : **tous les workers d'une task queue doivent enregistrer les mêmes workflows et activities**. Sinon une tâche peut tomber sur un worker qui ne sait pas la traiter.

### Router une activity vers une autre queue

```go
// Dans le workflow : cette activity sera exécutée par les workers de "terraform-runners"
tfCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
    TaskQueue:           "terraform-runners",
    StartToCloseTimeout: 30 * time.Minute,
    HeartbeatTimeout:    time.Minute,
})
err := workflow.ExecuteActivity(tfCtx, "TerraformApply", plan).Get(ctx, nil)
```

Ici l'activity est référencée **par son nom** (string), car elle peut vivre dans un autre binaire.

### Rate limiting par queue

```go
w := worker.New(c, "external-api", worker.Options{
    TaskQueueActivitiesPerSecond: 10, // limite globale (tous workers confondus)
    WorkerActivitiesPerSecond:    5,  // limite pour ce worker
})
```

---

## 7. Worker

Le **worker** est ton binaire : il se connecte au serveur, poll une task queue, exécute le code et renvoie les résultats. Il est sans état côté Temporal : tu peux en lancer autant que tu veux et les redémarrer à tout moment.

```go
package main

import (
    "log"

    "go.temporal.io/sdk/client"
    "go.temporal.io/sdk/worker"

    "example.com/myapp/app"
)

func main() {
    c, err := client.Dial(client.Options{
        HostPort:  "localhost:7233",
        Namespace: "default",
    })
    if err != nil {
        log.Fatalln("unable to create client", err)
    }
    defer c.Close()

    w := worker.New(c, "orders", worker.Options{
        MaxConcurrentActivityExecutionSize:     50,
        MaxConcurrentWorkflowTaskExecutionSize: 50,
    })

    w.RegisterWorkflow(app.OrderWorkflow)
    w.RegisterActivity(&app.Activities{
        Payments: app.NewPaymentClient(),
        Mailer:   app.NewMailer(),
    })

    // Bloque jusqu'à SIGINT/SIGTERM, puis arrêt propre
    if err := w.Run(worker.InterruptCh()); err != nil {
        log.Fatalln("worker stopped", err)
    }
}
```

Enregistrer sous un nom custom :

```go
w.RegisterWorkflowWithOptions(app.OrderWorkflow, workflow.RegisterOptions{Name: "order"})
w.RegisterActivityWithOptions(app.Charge, activity.RegisterOptions{Name: "charge"})
```

Tu peux aussi séparer les rôles : un binaire qui n'enregistre que des workflows, un autre que des activities (sur des queues différentes), c'est le pattern « app API + app worker ».

---

## 8. Client

Le **client** sert à interagir avec les workflows depuis ton API, un CLI ou un job : démarrer, attendre un résultat, signaler, interroger, annuler, terminer.

```go
package main

import (
    "context"
    "log"

    "go.temporal.io/api/enums/v1"
    "go.temporal.io/sdk/client"

    "example.com/myapp/app"
)

func main() {
    c, err := client.Dial(client.Options{HostPort: "localhost:7233"})
    if err != nil {
        log.Fatal(err)
    }
    defer c.Close()

    opts := client.StartWorkflowOptions{
        ID:        "order-1234",   // ID métier = déduplication
        TaskQueue: "orders",
        // Refuser de redémarrer si un workflow avec cet ID tourne déjà
        WorkflowIDConflictPolicy: enums.WORKFLOW_ID_CONFLICT_POLICY_FAIL,
    }

    run, err := c.ExecuteWorkflow(context.Background(), opts, app.OrderWorkflow,
        app.OrderInput{OrderID: "1234", Amount: 4999})
    if err != nil {
        log.Fatal(err)
    }
    log.Println("started", run.GetID(), run.GetRunID())

    // Attente (optionnelle) du résultat
    var paymentID string
    if err := run.Get(context.Background(), &paymentID); err != nil {
        log.Fatal(err)
    }
    log.Println("payment:", paymentID)
}
```

Autres opérations courantes :

```go
// Récupérer un workflow existant et attendre son résultat
run := c.GetWorkflow(ctx, "order-1234", "") // runID vide = dernière exécution
err := run.Get(ctx, &result)

// Annulation propre (le workflow reçoit ctx.Done())
err = c.CancelWorkflow(ctx, "order-1234", "")

// Arrêt brutal (aucun code de nettoyage n'est exécuté)
err = c.TerminateWorkflow(ctx, "order-1234", "", "raison")
```

---

## 9. Signals, Queries et Updates

Trois façons de communiquer avec un workflow **en cours** :

| | Direction | Modifie l'état ? | Retourne une valeur ? | Synchrone ? |
|---|---|---|---|---|
| **Signal** | client → workflow | oui | non | non (fire-and-forget) |
| **Query** | client → workflow | **non** (lecture seule) | oui | oui |
| **Update** | client → workflow | oui | oui (+ validation) | oui |

### Côté workflow

```go
type ApprovalWorkflowState struct {
    Status   string
    Approved bool
}

func ApprovalWorkflow(ctx workflow.Context, requestID string) (string, error) {
    state := ApprovalWorkflowState{Status: "waiting"}

    // QUERY : lecture de l'état, pas d'effet de bord
    if err := workflow.SetQueryHandler(ctx, "status", func() (ApprovalWorkflowState, error) {
        return state, nil
    }); err != nil {
        return "", err
    }

    // UPDATE : modifie l'état, avec un validateur et une valeur de retour
    if err := workflow.SetUpdateHandlerWithOptions(ctx, "set-comment",
        func(ctx workflow.Context, comment string) (string, error) {
            state.Status = "commented: " + comment
            return state.Status, nil
        },
        workflow.UpdateHandlerOptions{
            Validator: func(ctx workflow.Context, comment string) error {
                if comment == "" {
                    return errors.New("comment must not be empty") // rejeté, rien dans l'historique
                }
                return nil
            },
        },
    ); err != nil {
        return "", err
    }

    // SIGNAL : on attend la décision
    var approved bool
    workflow.GetSignalChannel(ctx, "approve").Receive(ctx, &approved)

    state.Approved = approved
    if approved {
        state.Status = "approved"
    } else {
        state.Status = "rejected"
    }
    return state.Status, nil
}
```

### Côté client

```go
// Signal
err := c.SignalWorkflow(ctx, "approval-42", "", "approve", true)

// Query
val, err := c.QueryWorkflow(ctx, "approval-42", "", "status")
var st app.ApprovalWorkflowState
err = val.Get(&st)

// Update
handle, err := c.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
    WorkflowID:   "approval-42",
    UpdateName:   "set-comment",
    Args:         []interface{}{"looks good"},
    WaitForStage: client.WorkflowUpdateStageCompleted,
})
var res string
err = handle.Get(ctx, &res)

// Signal-With-Start : démarre le workflow s'il n'existe pas, puis lui envoie le signal
_, err = c.SignalWithStartWorkflow(ctx, "approval-42", "approve", true,
    client.StartWorkflowOptions{TaskQueue: "approvals"}, app.ApprovalWorkflow, "req-42")
```

---

## 10. Timers et Selector

Les timers sont **durables** : un `workflow.Sleep(ctx, 30*24*time.Hour)` survit aux redémarrages et ne consomme aucune ressource pendant l'attente.

```go
// Attente simple
_ = workflow.Sleep(ctx, 24*time.Hour)
```

Le **Selector** est l'équivalent déterministe de `select {}` : il attend le premier événement parmi plusieurs (signal, timer, future d'activity).

```go
// Attendre une approbation, avec un timeout de 48 h
func ApprovalWithTimeout(ctx workflow.Context) (string, error) {
    approveCh := workflow.GetSignalChannel(ctx, "approve")

    timerCtx, cancelTimer := workflow.WithCancel(ctx)
    timer := workflow.NewTimer(timerCtx, 48*time.Hour)

    var result string
    sel := workflow.NewSelector(ctx)

    sel.AddReceive(approveCh, func(ch workflow.ReceiveChannel, more bool) {
        var ok bool
        ch.Receive(ctx, &ok)
        cancelTimer() // le timer n'est plus utile
        if ok {
            result = "approved"
        } else {
            result = "rejected"
        }
    })

    sel.AddFuture(timer, func(f workflow.Future) {
        if f.Get(ctx, nil) == nil {
            result = "expired"
        }
    })

    sel.Select(ctx) // bloque jusqu'au premier événement
    return result, nil
}
```

### Parallélisme dans un workflow

N'utilise pas `go func()` : utilise `workflow.Go` ou lance plusieurs activities puis attends leurs futures.

```go
var a *Activities
futures := make([]workflow.Future, 0, len(regions))
for _, r := range regions {
    futures = append(futures, workflow.ExecuteActivity(ctx, a.Deploy, r))
}
for _, f := range futures {
    if err := f.Get(ctx, nil); err != nil {
        return err
    }
}
```

---

## 11. Child Workflows

Un **child workflow** est un workflow démarré par un autre. Utile pour :
- découper une logique complexe en unités réutilisables ;
- isoler un historique volumineux (chaque enfant a le sien) ;
- donner une identité propre (Workflow ID) à une sous-tâche.

```go
func ParentWorkflow(ctx workflow.Context, envs []string) error {
    for _, env := range envs {
        cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
            WorkflowID: "deploy-" + env,
            // Que faire de l'enfant si le parent se termine ?
            ParentClosePolicy: enums.PARENT_CLOSE_POLICY_TERMINATE,
        })
        var out string
        if err := workflow.ExecuteChildWorkflow(cctx, DeployWorkflow, env).Get(ctx, &out); err != nil {
            return err
        }
    }
    return nil
}
```

**Activity ou child workflow ?** Si c'est une simple opération d'I/O, utilise une activity. Choisis un child workflow si la sous-tâche a besoin d'orchestration propre (plusieurs étapes, signaux, timers longs).

---

## 12. Continue-As-New

L'historique d'un workflow a une taille limitée (alerte vers 10 000 événements, limite dure autour de 50 000 événements ou 50 Mo). Pour un workflow très long ou infini (boucle de polling, entité « vivante »), on **redémarre** le workflow avec un nouvel historique vierge et un état transmis en paramètre.

```go
func PollerWorkflow(ctx workflow.Context, state PollerState) error {
    var a *Activities
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})

    for i := 0; i < 500; i++ {
        if err := workflow.ExecuteActivity(ctx, a.CheckSomething, state.Cursor).Get(ctx, &state.Cursor); err != nil {
            return err
        }
        _ = workflow.Sleep(ctx, 5*time.Minute)
    }

    // Même Workflow ID, nouveau Run ID, historique réinitialisé
    return workflow.NewContinueAsNewError(ctx, PollerWorkflow, state)
}
```

Le SDK peut aussi te dire quand le faire : `workflow.GetInfo(ctx).GetContinueAsNewSuggested()`.

---

## 13. Retry Policies et timeouts

### Timeouts d'activity

| Timeout | Signification |
|---|---|
| `ScheduleToStartTimeout` | Temps max passé dans la queue avant d'être pris par un worker. Rarement utile. |
| `StartToCloseTimeout` | Durée max **d'une tentative**. **À toujours définir.** |
| `ScheduleToCloseTimeout` | Durée max totale, retries compris. |
| `HeartbeatTimeout` | Délai max entre deux heartbeats. |

### Retry policy

Par défaut, les activities sont **réessayées indéfiniment** avec un backoff exponentiel. Les workflows, eux, ne sont **pas** réessayés par défaut.

```go
ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
    StartToCloseTimeout: 10 * time.Second,
    RetryPolicy: &temporal.RetryPolicy{
        InitialInterval:        time.Second,
        BackoffCoefficient:     2.0,
        MaximumInterval:        time.Minute,
        MaximumAttempts:        5, // 0 = illimité
        NonRetryableErrorTypes: []string{"CardDeclined", "InvalidInput"},
    },
})
```

### Gestion d'erreur dans le workflow

```go
err := workflow.ExecuteActivity(ctx, a.ChargeCard, id, amount).Get(ctx, &pid)
if err != nil {
    var appErr *temporal.ApplicationError
    if errors.As(err, &appErr) && appErr.Type() == "CardDeclined" {
        // compensation, notification, etc.
        return "", nil
    }
    return "", err
}
```

### Pattern Saga (compensation)

```go
func BookTripWorkflow(ctx workflow.Context, trip Trip) (err error) {
    var a *Activities
    ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute})

    var compensations []func(workflow.Context) error
    defer func() {
        if err != nil {
            // Contexte déconnecté : les compensations tournent même si le workflow est annulé
            dctx, _ := workflow.NewDisconnectedContext(ctx)
            for i := len(compensations) - 1; i >= 0; i-- {
                _ = compensations[i](dctx)
            }
        }
    }()

    if err = workflow.ExecuteActivity(ctx, a.BookFlight, trip).Get(ctx, nil); err != nil {
        return err
    }
    compensations = append(compensations, func(c workflow.Context) error {
        return workflow.ExecuteActivity(c, a.CancelFlight, trip).Get(c, nil)
    })

    if err = workflow.ExecuteActivity(ctx, a.BookHotel, trip).Get(ctx, nil); err != nil {
        return err
    }
    compensations = append(compensations, func(c workflow.Context) error {
        return workflow.ExecuteActivity(c, a.CancelHotel, trip).Get(c, nil)
    })

    return nil
}
```

---

## 14. Schedules

Les **schedules** remplacent le cron : ils démarrent un workflow à intervalle régulier et se pilotent (pause, backfill, mise à jour) via l'API, le CLI ou l'UI.

```go
sc := c.ScheduleClient()

_, err := sc.Create(ctx, client.ScheduleOptions{
    ID: "nightly-report",
    Spec: client.ScheduleSpec{
        CronExpressions: []string{"0 2 * * *"}, // 2 h du matin
    },
    Action: &client.ScheduleWorkflowAction{
        ID:        "nightly-report-run",
        Workflow:  app.ReportWorkflow,
        TaskQueue: "reports",
        Args:      []interface{}{"daily"},
    },
})
```

```bash
temporal schedule list
temporal schedule toggle --schedule-id nightly-report --pause --reason "maintenance"
temporal schedule trigger --schedule-id nightly-report   # exécution immédiate
```

---

## 15. Search Attributes

Les **search attributes** sont des champs indexés qui permettent de filtrer les workflows (UI, CLI, `ListWorkflow`). Il en existe des built-in (`WorkflowType`, `ExecutionStatus`, `StartTime`…) et tu peux en créer.

```bash
temporal operator search-attribute create --name CustomerID --type Keyword
```

```go
var customerKey = temporal.NewSearchAttributeKeyKeyword("CustomerID")

// Au démarrage, côté client
opts := client.StartWorkflowOptions{
    ID:        "order-1234",
    TaskQueue: "orders",
    TypedSearchAttributes: temporal.NewSearchAttributes(customerKey.ValueSet("cust-42")),
}

// Ou depuis le workflow, en cours d'exécution
_ = workflow.UpsertTypedSearchAttributes(ctx, customerKey.ValueSet("cust-42"))
```

```bash
temporal workflow list --query 'CustomerID="cust-42" AND ExecutionStatus="Running"'
```

---

## 16. Versioning (évolution du code)

Puisque les workflows sont rejoués, **modifier la séquence de commandes** d'un workflow en cours casse le replay (erreur de non-déterminisme). Deux approches :

### a) `workflow.GetVersion` (patching)

```go
v := workflow.GetVersion(ctx, "add-fraud-check", workflow.DefaultVersion, 1)
if v == 1 {
    // Nouveau code : uniquement pour les exécutions démarrées après le déploiement
    if err := workflow.ExecuteActivity(ctx, a.FraudCheck, in.OrderID).Get(ctx, nil); err != nil {
        return "", err
    }
}
// Les anciennes exécutions (DefaultVersion) passent à côté
```

Quand toutes les anciennes exécutions sont terminées, tu peux supprimer la branche `DefaultVersion` (en gardant l'appel `GetVersion` avec un minimum à 1).

### b) Worker Versioning (déploiements)

Les workers sont taggés avec une version de build ; les workflows en cours restent épinglés sur l'ancienne version pendant que les nouveaux partent sur la nouvelle. Plus propre pour des changements importants, mais demande de garder les anciens workers en vie le temps du drain. L'API évolue : vérifie la doc du SDK pour la version que tu utilises.

**Astuce** : pour un changement radical, crée simplement un nouveau type de workflow (`OrderWorkflowV2`).

---

## 17. Tests

Le SDK fournit un environnement de test qui simule le serveur et **accélère le temps** (les timers sont instantanés).

```go
package app

import (
    "testing"

    "github.com/stretchr/testify/mock"
    "github.com/stretchr/testify/require"
    "go.temporal.io/sdk/testsuite"
)

func TestOrderWorkflow(t *testing.T) {
    var ts testsuite.WorkflowTestSuite
    env := ts.NewTestWorkflowEnvironment()

    var a *Activities
    env.RegisterActivity(a)
    env.OnActivity(a.ChargeCard, mock.Anything, "1234", int64(4999)).Return("pay-1", nil)
    env.OnActivity(a.SendConfirmation, mock.Anything, "1234").Return(nil)

    env.ExecuteWorkflow(OrderWorkflow, OrderInput{OrderID: "1234", Amount: 4999})

    require.True(t, env.IsWorkflowCompleted())
    require.NoError(t, env.GetWorkflowError())

    var res string
    require.NoError(t, env.GetWorkflowResult(&res))
    require.Equal(t, "pay-1", res)
}

func TestApprovalWithSignal(t *testing.T) {
    var ts testsuite.WorkflowTestSuite
    env := ts.NewTestWorkflowEnvironment()

    // Envoie le signal après 1 h de temps simulé
    env.RegisterDelayedCallback(func() {
        env.SignalWorkflow("approve", true)
    }, time.Hour)

    env.ExecuteWorkflow(ApprovalWithTimeout)

    var res string
    require.NoError(t, env.GetWorkflowResult(&res))
    require.Equal(t, "approved", res)
}
```

**Test de replay** : rejoue des historiques réels (exportés en JSON depuis l'UI ou le CLI) contre ton nouveau code pour détecter un non-déterminisme **avant** le déploiement.

```go
func TestReplay(t *testing.T) {
    replayer := worker.NewWorkflowReplayer()
    replayer.RegisterWorkflow(OrderWorkflow)
    err := replayer.ReplayWorkflowHistoryFromJSONFile(nil, "testdata/order-history.json")
    require.NoError(t, err)
}
```

---

## 18. Règles de déterminisme : l'aide-mémoire

| ❌ À ne pas faire dans un workflow | ✅ Alternative |
|---|---|
| `time.Now()` | `workflow.Now(ctx)` |
| `time.Sleep(d)` | `workflow.Sleep(ctx, d)` |
| `time.After` / `time.NewTimer` | `workflow.NewTimer(ctx, d)` |
| `go func() {...}()` | `workflow.Go(ctx, func(ctx workflow.Context) {...})` |
| `chan` natif | `workflow.NewChannel(ctx)` |
| `select {}` | `workflow.NewSelector(ctx)` |
| `sync.Mutex` | inutile (un seul thread logique) ou `workflow.NewMutex` |
| `rand.Int()`, `uuid.New()` | `workflow.SideEffect(ctx, ...)` ou une activity |
| HTTP, DB, fichiers, env vars | une **activity** |
| `range` sur une `map` | trier les clés avant d'itérer |
| `log.Printf` | `workflow.GetLogger(ctx)` (ne log pas pendant le replay) |
| variables globales mutables | état local au workflow |

Exemple de `SideEffect` :

```go
var id string
_ = workflow.SideEffect(ctx, func(ctx workflow.Context) interface{} {
    return uuid.NewString()
}).Get(&id)
```

L'outil `workflowcheck` (`go.temporal.io/sdk/contrib/tools/workflowcheck`) détecte statiquement une partie de ces erreurs.

---

## 19. Structure de projet conseillée

```
myapp/
├── cmd/
│   ├── api/          # Serveur HTTP : utilise le client Temporal (start, signal, query)
│   │   └── main.go
│   └── worker/       # Worker : enregistre workflows + activities
│       └── main.go
├── internal/
│   ├── workflows/    # Code déterministe uniquement
│   │   ├── order.go
│   │   └── order_test.go
│   ├── activities/   # Effets de bord, dépendances injectées via struct
│   │   └── payments.go
│   └── shared/       # Types d'entrée/sortie, noms de task queues, noms de signaux
│       └── constants.go
└── go.mod
```

```go
// internal/shared/constants.go
package shared

const (
    OrdersTaskQueue = "orders"
    SignalApprove   = "approve"
    QueryStatus     = "status"
)
```

Conseils :
- **Un seul struct d'entrée** par workflow et par activity (ex. `OrderInput`) : ajouter un champ plus tard reste rétrocompatible, alors qu'ajouter un paramètre positionnel ne l'est pas.
- Centraliser les noms de task queues, signaux et queries dans un package partagé.
- Garder les workflows **fins** (orchestration) et les activities **idempotentes**.
- Payloads raisonnables : pas de fichiers de plusieurs Mo dans les arguments, passer plutôt une référence (clé S3, ID en base).

---

## Liens utiles

- Documentation : https://docs.temporal.io
- SDK Go : https://github.com/temporalio/sdk-go
- Exemples officiels Go : https://github.com/temporalio/samples-go
- CLI : https://docs.temporal.io/cli
