# Terraform via Temporal : API Huma + worker

Deux applications Go **indépendantes** (deux `go.mod`, aucun code partagé) :

```
api/      API REST Huma v2 (chi) qui démarre et interroge les workflows
worker/   Worker Temporal qui exécute terraform init → plan → apply
          worker/terraform/ : projet d'exemple (random_pet, random_integer, null_resource)
```

Le contrat entre les deux est uniquement : le nom du workflow (`TerraformWorkflow`),
la task queue (`terraform-task-queue`) et la forme JSON de l'entrée / du résultat.

## Démarrage

Prérequis : Go ≥ 1.24, CLI `temporal`, `terraform` ≥ 1.5 dans le PATH du worker.

```bash
make deps        # go mod tidy dans les deux modules
make temporal    # terminal 1 : serveur Temporal de dev (UI : http://localhost:8233)
make worker      # terminal 2
make api         # terminal 3 : http://localhost:8080/docs
```

## Utilisation

```bash
# 1. Lancer un run (202 Accepted + Location)
curl -s -X POST localhost:8080/runs \
  -H 'Content-Type: application/json' \
  -d '{"variables": {"pet_prefix": "dev", "pet_length": "3"}, "plan_only": false}'
# {"workflow_id":"terraform-3f1c…","run_id":"…","status_url":"/runs/terraform-3f1c…"}

# 2. Interroger le résultat
curl -s localhost:8080/runs/terraform-3f1c…
```

Réponse une fois terminé :

```json
{
  "workflow_id": "terraform-3f1c…",
  "run_id": "…",
  "status": "completed",
  "result": {
    "workspace_dir": "/tmp/terraform-runs/terraform-3f1c…",
    "applied": true,
    "steps": [
      {"step": "init",  "stdout": "…", "duration_ms": 2100},
      {"step": "plan",  "stdout": "Plan: 3 to add…", "duration_ms": 800},
      {"step": "apply", "stdout": "Apply complete! Resources: 3 added…", "duration_ms": 600}
    ],
    "outputs": {"pet_name": "dev-happy-brave-cat", "port": 8421, "null_resource_id": "…"}
  }
}
```

`status` ∈ `running | completed | failed | canceled | terminated | timed_out | continued_as_new | unknown`.
En cas d'échec, `error` est un objet structuré, la sortie terraform étant découpée ligne par ligne :

```json
"error": {
  "message": "terraform plan failed: terraform plan -input=false -no-color -out=tfplan -var=property1=foo: exit status 1",
  "type": "TerraformError",
  "activity": "Plan",
  "retryable": true,
  "details": [
    "Error: Value for undeclared variable",
    "A variable named \"property1\" was assigned on the command line, but the root",
    "module does not declare a variable of that name. To use this value, add a",
    "\"variable\" block to the configuration."
  ]
}
```

| Code | Cas |
|------|-----|
| 202 | run démarré |
| 200 | statut renvoyé (y compris `failed`) |
| 404 | workflow inconnu |
| 422 | corps ou identifiant invalide (nom de variable, type…) |
| 502 | Temporal injoignable |

## Configuration (variables d'environnement)

| Variable | Défaut | App |
|---|---|---|
| `TEMPORAL_ADDRESS` | `localhost:7233` | les deux |
| `TEMPORAL_NAMESPACE` | `default` | les deux |
| `TASK_QUEUE` | `terraform-task-queue` | les deux |
| `API_ADDR` | `:8080` | api |
| `WORKFLOW_NAME` | `TerraformWorkflow` | api |
| `TF_BINARY` | `terraform` | worker |
| `TF_TEMPLATE_DIR` | `./terraform` | worker |
| `TF_WORK_DIR` | `$TMPDIR/terraform-runs` | worker |

## Choix de conception

- **Un répertoire par run** : le projet modèle est copié dans `TF_WORK_DIR/<workflow_id>`
  (sans `.terraform`, états ni plans), donc chaque run a son propre état et les runs
  concurrents ne se marchent pas dessus.
- **Activités** : `PrepareWorkspace`, `Init`, `Plan` (`-out=tfplan`), `Apply` (applique le plan
  sauvegardé), `Output` (`terraform output -json`, valeurs sensibles masquées).
- **Retries** : 3 tentatives pour init/plan/output ; `Apply` est non réessayable (un plan
  partiellement appliqué devient « stale ») ; les entrées invalides (`InvalidInput`) ne sont
  jamais réessayées.
- **Sécurité** : terraform est lancé via `exec` sans shell ; noms de variables validés
  (`^[A-Za-z_][A-Za-z0-9_]*$`) côté API **et** côté worker ; les activités refusent tout
  répertoire hors de `TF_WORK_DIR` ; les erreurs internes ne sont pas renvoyées au client HTTP.
- **Sorties tronquées** à 32 Ko par étape (limite de payload Temporal).

### Limite connue : plusieurs workers

Les activités partagent un répertoire local : avec **plusieurs** workers, init/plan/apply
d'un même run doivent tourner sur la même machine. Solutions : sessions Temporal
(`workflow.CreateSession`), task queue par hôte, ou une seule activité qui enchaîne les
trois commandes. Avec un worker unique (cas de ce projet), aucun souci.

## Tests

```bash
make test   # go test -race -cover ./... dans les deux modules
```

| Package | Ce qui est testé |
|---|---|
| `worker/internal/terraform` | arguments des commandes, validation, parsing des outputs, vraie exécution via `/bin/sh` (exit code, stderr, annulation), copie du workspace, protection path traversal |
| `worker/internal/activities` | activités avec `TestActivityEnvironment` et un faux runner : succès, erreurs réessayables / non réessayables, répertoire hors work dir |
| `worker/internal/workflows` | workflow avec `TestWorkflowEnvironment` et activités mockées : chemin nominal, `plan_only`, variables invalides, échec du plan, retry de l'init |
| `api/internal/model` | validation et compatibilité JSON avec le worker |
| `api/internal/runs` | service Temporal avec un faux client : démarrage, statuts, résultat, erreur, 404 |
| `api/internal/httpapi` | endpoints Huma avec `humatest` : 202/200/404/422/502, OpenAPI |
