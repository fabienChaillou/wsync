
---

Voici un exemple avec Temporal : 3 workflows qui ont chacun leur propre type d'input, et qui sont lancés l'un après l'autre depuis un handler HTTP. Chacun fait juste un `workflow.Sleep` de 2s.

```go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

const taskQueue = "demo-queue"

// ---------- Inputs différents ----------

type InputA struct {
	Name string
}

type InputB struct {
	Count int
}

type InputC struct {
	Enabled bool
	Tags    []string
}

// ---------- Workflows ----------

func WorkflowA(ctx workflow.Context, in InputA) (string, error) {
	workflow.GetLogger(ctx).Info("WorkflowA start", "name", in.Name)
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("A ok (name=%s)", in.Name), nil
}

func WorkflowB(ctx workflow.Context, in InputB) (string, error) {
	workflow.GetLogger(ctx).Info("WorkflowB start", "count", in.Count)
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("B ok (count=%d)", in.Count), nil
}

func WorkflowC(ctx workflow.Context, in InputC) (string, error) {
	workflow.GetLogger(ctx).Info("WorkflowC start", "enabled", in.Enabled)
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("C ok (enabled=%t, tags=%v)", in.Enabled, in.Tags), nil
}

// ---------- Helper : lance un workflow et attend son résultat ----------

func runWorkflow(ctx context.Context, c client.Client, id string, wf interface{}, in interface{}, out interface{}) error {
	run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        id,
		TaskQueue: taskQueue,
	}, wf, in)
	if err != nil {
		return fmt.Errorf("start %s: %w", id, err)
	}
	if err := run.Get(ctx, out); err != nil {
		return fmt.Errorf("result %s: %w", id, err)
	}
	return nil
}

// ---------- Handler HTTP ----------

type Response struct {
	A        string `json:"a"`
	B        string `json:"b"`
	C        string `json:"c"`
	Duration string `json:"duration"`
}

func handler(c client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		start := time.Now()
		reqID := fmt.Sprintf("%d", start.UnixNano())

		var resp Response

		// 1. Workflow A
		if err := runWorkflow(ctx, c, "wf-a-"+reqID, WorkflowA, InputA{Name: "fagood"}, &resp.A); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// 2. Workflow B (peut utiliser le résultat de A si besoin)
		if err := runWorkflow(ctx, c, "wf-b-"+reqID, WorkflowB, InputB{Count: 42}, &resp.B); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// 3. Workflow C
		if err := runWorkflow(ctx, c, "wf-c-"+reqID, WorkflowC, InputC{Enabled: true, Tags: []string{"x", "y"}}, &resp.C); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		resp.Duration = time.Since(start).String()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// ---------- main ----------

func main() {
	c, err := client.Dial(client.Options{}) // localhost:7233 par défaut
	if err != nil {
		log.Fatalf("temporal client: %v", err)
	}
	defer c.Close()

	// Worker dans le même process pour l'exemple
	wk := worker.New(c, taskQueue, worker.Options{})
	wk.RegisterWorkflow(WorkflowA)
	wk.RegisterWorkflow(WorkflowB)
	wk.RegisterWorkflow(WorkflowC)
	if err := wk.Start(); err != nil {
		log.Fatalf("worker: %v", err)
	}
	defer wk.Stop()

	http.HandleFunc("/run", handler(c))
	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
```

Pour tester :

```bash
temporal server start-dev   # dans un autre terminal
go mod init demo && go get go.temporal.io/sdk
go run .
curl localhost:8080/run
# {"a":"A ok (name=fagood)","b":"B ok (count=42)","c":"C ok (enabled=true, tags=[x y])","duration":"6.0...s"}
```

Quelques remarques :

- Dans un workflow, utilise `workflow.Sleep` et pas `time.Sleep`. Ça garde le code déterministe et Temporal stocke le timer de façon durable.
- Le handler bloque environ 6s. Si le client HTTP ou un reverse proxy a un timeout plus court, `r.Context()` sera annulé. Le `run.Get` s'arrête alors, mais pas le workflow lui-même, qui continue de tourner côté Temporal.
- Si tu as besoin que la séquence A → B → C soit garantie même en cas de crash du serveur HTTP, le mieux est un workflow parent qui lance les 3 avec `workflow.ExecuteChildWorkflow(...).Get(ctx, &res)`. Le handler n'a alors qu'un seul workflow à démarrer, et il peut soit attendre son résultat, soit répondre tout de suite avec un `202` et l'ID du workflow.

Je peux te montrer la version avec le workflow parent et les child workflows si tu veux.

---

Je vais réécrire l'exemple avec un workflow parent qui garantit l'ordre et deux endpoints : un pour lancer, un pour consulter. Je vérifie aussi qu'il compile.

J'ai modifié l'exemple, c'est dans `main.go`. Par contre je n'ai pas pu le compiler ici : mon environnement n'a pas réussi à télécharger le SDK Temporal. Lance un `go build` chez toi avant de t'en servir.

**Ce qui change :**

- **L'ordre est garanti.** Un `OrchestratorWorkflow` parent lance A, puis B, puis C comme child workflows avec `ExecuteChildWorkflow(...).Get(...)`. Temporal enregistre l'avancement, donc si le serveur HTTP ou le worker plante, la séquence repart là où elle s'était arrêtée.
- **Les IDs sont connus tout de suite.** Ceux des enfants sont calculés à partir de l'ID du parent (`<parentID>-a`, `-b`, `-c`). Le POST peut donc les renvoyer avant même que les enfants aient démarré.
- **Il y a maintenant deux endpoints** (avec le routing de Go 1.22 et plus) :
  - `POST /workflows` reçoit les 3 inputs dans le body, lance le parent et répond `202` avec tous les IDs.
  - `GET /workflows/{id}` renvoie le statut du parent et de chaque étape, avec le résultat si l'étape est terminée ou l'erreur si elle a échoué. Une étape qui n'a pas encore démarré apparaît en `NOT_FOUND`.

**Pour tester :**

```bash
temporal server start-dev
go mod init demo && go get go.temporal.io/sdk && go mod tidy
go run .

curl -s -X POST localhost:8080/workflows \
  -d '{"a":{"name":"fagood"},"b":{"count":42},"c":{"enabled":true,"tags":["x","y"]}}'
# 202 {"workflow_id":"orchestrator-173...","run_id":"...","steps":{"a":"orchestrator-173...-a",...}}

curl -s localhost:8080/workflows/orchestrator-173...
# à ~3s : A Completed, B Running, C NOT_FOUND
# à ~6s : tout Completed, avec le résultat agrégé sur le parent
```

**Pour la prod :**

- Remplace l'ID basé sur `time.Now()` par un UUID ou un ID métier. Avec un ID métier, relancer deux fois le même POST ne démarre pas deux fois le workflow.
- Le GET fait jusqu'à 4 appels `Describe` vers Temporal. Si tu veux un seul appel, ajoute un query handler sur le parent (`workflow.SetQueryHandler`) qui renvoie l'avancement des étapes.

---

Le server et le worker sont maintenant deux commandes séparées, et ils partagent le code des workflows. Tout est dans `temporal-demo.zip`. Je n'ai vérifié que la syntaxe avec `gofmt` : ici je ne peux pas télécharger le SDK Temporal, donc je n'ai pas pu compiler.

```
demo/
├── go.mod
├── internal/workflows/
│   ├── types.go       # TaskQueue, inputs/outputs, ChildID(), Steps
│   └── workflows.go   # OrchestratorWorkflow + WorkflowA/B/C
├── cmd/worker/main.go # enregistre les workflows et les exécute
└── cmd/server/main.go # API HTTP : démarre et consulte, n'exécute rien
```

**Qui fait quoi :**
- **Le worker** enregistre les 4 workflows sur la task queue `demo-queue`. Il tourne avec `w.Run(worker.InterruptCh())`, donc un SIGINT ou un SIGTERM l'arrête proprement.
- **Le server** ne contient aucun worker. Il se sert du client Temporal pour lancer `OrchestratorWorkflow` sur la même task queue, puis pour consulter les statuts.
- **Le package `internal/workflows`** est le contrat commun aux deux : le nom de la task queue, les types d'input et la règle qui fabrique les IDs des enfants (`<parentID>-a/b/c`). Si cette règle change d'un côté sans changer de l'autre, le GET ne retrouve plus les étapes.

**Pour lancer :**

```bash
cd demo && go get go.temporal.io/sdk && go mod tidy

temporal server start-dev     # terminal 1
go run ./cmd/worker           # terminal 2
go run ./cmd/server           # terminal 3

curl -s -X POST localhost:8080/workflows \
  -d '{"a":{"name":"fagood"},"b":{"count":42},"c":{"enabled":true,"tags":["x","y"]}}'
curl -s localhost:8080/workflows/<workflow_id>
```

Si tu fais le POST alors que le worker est arrêté, le workflow démarre quand même. Il reste en `Running` sans avancer, puis reprend dès que le worker se relance. C'est ce qui te garantit la séquence même si un déploiement ou un crash arrive au milieu.

---

### read workflow status

Il y a trois façons de récupérer le résultat d'un workflow terminé, selon l'endroit d'où tu interroges Temporal.

### 1. Depuis Go avec le SDK (ce que fait déjà ton `cmd/server`)

```go
// 1) Vérifier l'état (non bloquant)
desc, err := c.DescribeWorkflowExecution(ctx, workflowID, "") // runID "" = dernier run
status := desc.GetWorkflowExecutionInfo().GetStatus()       // RUNNING, COMPLETED, FAILED...

// 2) Lire le résultat
var res workflows.OrchestratorResult
err = c.GetWorkflow(ctx, workflowID, "").Get(ctx, &res)
```

- Sur un workflow terminé, `Get` répond tout de suite. Il lit le résultat dans l'événement de fin enregistré dans l'historique et le décode dans ta struct.
- Sur un workflow encore `Running`, `Get` **bloque jusqu'à la fin**. Il faut donc d'abord vérifier le statut avec `Describe`, comme dans ton handler GET.
- Si le workflow a échoué, `Get` renvoie l'erreur : le message, le type, et la cause si c'est un child qui a échoué.

Pour le résultat brut, sans struct Go, tu peux lire le dernier événement de l'historique :

```go
iter := c.GetWorkflowHistory(ctx, workflowID, "", false,
	enumspb.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT) // uniquement l'event de fin
for iter.HasNext() {
	ev, _ := iter.Next()
	if attrs := ev.GetWorkflowExecutionCompletedEventAttributes(); attrs != nil {
		for _, p := range attrs.GetResult().GetPayloads() {
			fmt.Println(string(p.GetData())) // JSON brut
		}
	}
}
```

### 2. En ligne de commande avec `temporal`

```bash
temporal workflow describe -w orchestrator-173...    # statut, dates, résultat
temporal workflow result   -w orchestrator-173...    # juste le résultat
temporal workflow show     -w orchestrator-173...    # tout l'historique
temporal workflow list -q 'WorkflowType="OrchestratorWorkflow" AND ExecutionStatus="Completed"'
```

C'est pratique pour débugger. Il y a aussi l'UI web du dev server sur `http://localhost:8233`.

### 3. En HTTP/REST directement, sans SDK

Les versions récentes du serveur Temporal exposent aussi une API HTTP. Sur le dev server, elle est en général sur le port 7243 :

```bash
# Describe (statut)
curl -s localhost:7243/api/v1/namespaces/default/workflows/orchestrator-173...

# Historique (le résultat est dans le dernier event)
curl -s localhost:7243/api/v1/namespaces/default/workflows/orchestrator-173.../history
```

Le résultat y est encodé en base64 dans `payloads[].data`, donc il faut le décoder. Vérifie le port et les chemins exacts avec ta version du serveur. En pratique, pour une app Go, le SDK est plus simple.

### À savoir : la rétention

Temporal ne garde un workflow terminé, avec son résultat, que pendant la **durée de rétention du namespace**. Une fois ce délai passé, `Describe` et `Get` renvoient `NotFound`. Si tes clients doivent pouvoir lire le résultat longtemps après, tu as deux options :
- augmenter la rétention, par exemple `temporal operator namespace update -n default --retention 30d` ;
- ou mieux : écrire le résultat dans ta propre base, avec une activity en fin d'`OrchestratorWorkflow`. Ton endpoint GET lit alors ta base pour les workflows terminés, et Temporal seulement pour ceux en cours.
