
---

Je vais écrire un petit projet Go complet (contrats partagés, logique de décision pure, handler Huma, worker Temporal), le compiler et lancer les tests avant de te l'envoyer.

Les tests de la logique passent. J'écris maintenant le handler Huma, les adaptateurs GORM/Temporal et le worker.

Le projet est dans **wsync.zip**. J'ai testé la logique de décision et l'enchaînement des workflows : 11 tests, tous passent. Le handler Huma, les adaptateurs GORM/Temporal et le worker, eux, n'ont pas pu être compilés ici, car je n'avais pas accès aux modules Go depuis mon environnement. Lance `go mod tidy && go test ./...` chez toi pour les vérifier. Les tests du handler (`humatest`) et du worker (`testsuite` de Temporal) sont déjà écrits.

## Organisation

```
internal/contracts   noms des workflows + structs d'input (aucune dépendance)
internal/wsync       Plan() pure + Service (interfaces Repo / Runner)  ← le cœur testable
internal/httpapi     handler Huma, ne connaît que l'interface Syncer
internal/adapters    GORM (table workspace) + TemporalRunner
internal/workflows   workflows + activités du worker
cmd/server, cmd/worker   seuls endroits qui assemblent les vraies implémentations
```

Le serveur et le worker ne partagent que `contracts`. Le serveur lance les workflows **par leur nom** et n'importe donc jamais le code du worker. Si tes deux applications sont dans deux dépôts, `contracts` devient un petit module partagé.

## La règle centrale

```go
switch {
case branche ET dossier changent: Switch(PullAfter=false) → Copy(PullAfter=false) → GitPull
case branche seule:               Switch(PullAfter=true)   // lance GitPull en workflow enfant
case dossier seul:                Copy(PullAfter=true)     // idem
default:                          GitPull
}
```

## Choix que j'ai faits (à valider)

- **Un champ `PullAfter` dans les inputs.** Tes deux règles se contredisent quand la branche et le dossier changent tous les deux : chaque workflow appellerait GitPull, et le handler aussi, soit 3 pulls. J'ai donc ajouté ce champ. Il vaut `true` quand un seul des deux change. Il vaut `false` quand le handler enchaîne lui-même les 3 workflows, et on n'a alors qu'un seul pull, à la fin.
- **Ordre quand les deux changent :** d'abord le changement de branche, puis la copie, qui se fait sur la nouvelle branche.
- **Une valeur vide dans la requête veut dire « pas de changement ».**
- **Exécution séquentielle :** `TemporalRunner.Run` fait `ExecuteWorkflow` puis `run.Get()`. Au premier échec, on s'arrête et les workflows suivants ne sont pas lancés.
- **Mise à jour de la base :** `vcs_branch` et `vcs_directory` sont mis à jour seulement si tout a réussi. Sans ça, la requête suivante verrait toujours une différence.
- **ID de workflow fixe** (`<workspaceID>-<NomDuWorkflow>`) : Temporal refuse alors de lancer deux fois le même workflow en parallèle sur un même workspace.

Attention, la requête HTTP reste bloquée jusqu'à la fin des workflows. Si ça devient long, il faudra soit renvoyer un `202` et faire l'enchaînement en tâche de fond, soit le déplacer dans un workflow parent. Ça va contre ta demande de le faire dans le handler, donc je ne l'ai pas fait.

---

Je reprends le code en partant de ton existant (mise à jour en base, puis lancement du workflow git). Je n'ajoute que la stratégie, et j'ajoute des tests de non-régression qui vérifient que le comportement actuel ne change pas.

Maintenant j'aligne le handler et l'adaptateur GORM sur ce nouveau flux.

J'ai mis à jour **wsync.zip** pour partir de ton existant. L'évolution tient en **deux ajouts** dans ton endpoint, et tout le reste ne change pas. Les 8 tests de la logique passent, dont deux tests de non-régression.

## Ce qui change dans ton handler

```go
before, _ := repo.Get(ctx, id)            // NOUVEAU : on lit l'état actuel AVANT la mise à jour
after, _  := repo.Update(ctx, id, req)    // EXISTANT : ta mise à jour en base
steps     := Plan(before, after)          // NOUVEAU : la stratégie
for _, st := range steps {                // EXISTANT généralisé : avant, un seul workflow ; maintenant 1 à 3, lancés l'un après l'autre
    runner.Run(ctx, id+"-"+st.Workflow, st.Workflow, st.Input)
}
```

Le point important, c'est la lecture **avant** la mise à jour. Aujourd'hui tu écris en base d'abord. Si on comparait la requête à la base après l'écriture, on ne verrait jamais de différence. `Plan` compare donc l'état avant et l'état après mise à jour, et ne regarde pas la requête elle-même. Avantage : ta logique d'update existante (champs vides, valeurs par défaut, etc.) reste la seule source de vérité.

## La stratégie

| Branche modifiée | Dossier modifié | Workflows lancés |
|---|---|---|
| non | non | ton workflow git actuel, **avec le même input qu'aujourd'hui** |
| oui | non | `SwitchBranch`, qui lance ensuite le pull |
| non | oui | `CopyTfstateAndTfvars`, qui lance ensuite le pull |
| oui | oui | `SwitchBranch`, puis `Copy`, puis le pull, enchaînés par le serveur |

Le test `TestUpdateAndSync_ExistingBehaviourUnchanged` vérifie le cas « rien ne change » : un seul appel, avec exactement l'input d'avant. C'est ce test qui garantit que le fonctionnement initial est conservé.

## Ce que tu dois adapter

- **Le nom du workflow :** dans `contracts`, remplace `GitPullWorkflow` par le nom de ton workflow existant (tu parles de `gitCloneWorkflow`), et garde son input tel quel.
- **La mise à jour en base :** `GormWorkspaceRepo.Update` est un exemple. Branche ta logique d'update existante à cet endroit, elle doit simplement renvoyer le workspace après mise à jour.
- **Le worker :** il ajoute deux workflows (`SwitchBranch` fait `git fetch` puis `git checkout`, `Copy` copie `terraform.tfstate` et `*.tfvars`). Ils appellent ton workflow existant comme workflow enfant, sans le modifier.

## Un risque hérité de l'ordre actuel

La base est mise à jour **avant** les workflows. Si `SwitchBranch` échoue, la base contient la nouvelle branche alors que le disque est resté sur l'ancienne. À la requête suivante, aucune différence n'est détectée, et le switch n'est jamais relancé. Deux façons de corriger ça :

- mettre à jour `vcs_branch` et `vcs_directory` seulement après le succès des workflows ;
- ou faire en sorte que les activités vérifient l'état réel du dépôt sur le disque, par exemple la branche courante, au lieu de se fier à la base.

Je ne l'ai pas changé, pour ne rien toucher au comportement actuel.

Comme la première fois, le handler, les adaptateurs et le worker n'ont pas pu être compilés ici : lance `go mod tidy && go test ./...` chez toi.

---
Dans ce cas, côté serveur, il te suffit de reprendre **`internal/wsync/plan.go`** et **`plan_test.go`** du zip : la fonction `Plan` est pure et ne dépend que des noms et des inputs des workflows. Le repository, les adaptateurs et le worker du zip ne te servent pas, puisque tu les as déjà.

Dans ton handler d'update existant, il n'y a que deux modifications à faire :

```go
func (h *Handler) UpdateWorkspace(ctx context.Context, in *UpdateWorkspaceInput) (*UpdateWorkspaceOutput, error) {
	// 1. NOUVEAU : on garde l'état actuel avant la mise à jour
	before, err := h.repo.Get(ctx, in.ID)
	if err != nil {
		return nil, err
	}

	// EXISTANT : ta mise à jour en base, inchangée
	after, err := h.repo.Update(ctx, in.ID, in.Body)
	if err != nil {
		return nil, err
	}

	// 2. MODIFIÉ : avant, un seul ExecuteWorkflow(gitClone...) ;
	//    maintenant, on lance les workflows renvoyés par Plan, l'un après l'autre
	for _, st := range wsync.Plan(toWorkspace(before), toWorkspace(after)) {
		run, err := h.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:        after.ID + "-" + st.Workflow,
			TaskQueue: taskQueue,
		}, st.Workflow, st.Input)
		if err != nil {
			return nil, err
		}
		if err := run.Get(ctx, nil); err != nil { // on attend la fin avant de lancer le suivant
			return nil, err
		}
	}
	return toOutput(after), nil
}
```

Dans `Plan`, adapte les constantes de noms de workflows et les structs d'input à celles que ton worker utilise déjà. Quand rien ne change, `Plan` renvoie uniquement ton workflow git actuel avec le même input, donc le comportement initial est conservé.

Il reste un point à vérifier dans ton worker : est-ce que `SwitchBranch` et `CopyTfstateAndTfvars` lancent déjà le pull à la fin ? Ça décide du cas où la branche et le dossier changent tous les deux :

- **Oui, et toujours :** dans ce cas, le serveur doit lancer seulement `SwitchBranch` puis `Copy`. Si le serveur ajoute un 3e workflow de pull, tu fais trois pulls. Il suffit de retirer l'ajout de `gitPull(after)` dans le cas où les deux changent, et le worker n'a pas besoin d'être modifié.
- **Oui, mais tu veux garder les 3 workflows enchaînés par le serveur :** ajoute le champ `PullAfter` dans leurs inputs. `Plan` le met déjà à `false` quand les deux changent, pour qu'il n'y ait qu'un seul pull, à la fin.

Lequel des deux correspond à ton worker ? Je t'ajuste `Plan` et ses tests en conséquence.

---
Pour des workflows longs, ni l'un ni l'autre tel quel : il ne faut pas garder la requête HTTP ouverte, et le fichier de log n'est pas le bon endroit pour lire les succès et les erreurs. C'est **Temporal qui fait foi**, et le serveur l'interroge via son API.

## Ce que je recommande

1. Le `POST` met à jour la base, calcule le `Plan`, lance **un seul workflow parent** sans attendre sa fin, et répond `202 Accepted` avec un identifiant d'opération.
2. Le workflow parent exécute les 2 ou 3 workflows enfants l'un après l'autre et tient à jour l'état de chaque étape. Le serveur peut lire cet état via une **query** Temporal.
3. Un `GET /workspaces/{id}/operations/{opId}` interroge Temporal et renvoie au client l'état de chaque étape : `pending`, `running`, `succeeded`, `failed` ou `skipped`, avec le message d'erreur s'il y en a un.

Pourquoi déplacer l'enchaînement dans un workflow parent plutôt que de le garder dans le handler ? Une boucle dans une goroutine du serveur disparaît si le serveur redémarre en cours de route. Un workflow parent, lui, survit aux redémarrages et garde l'historique. Tu n'as qu'un seul ID à suivre, et tes 3 workflows existants n'ont pas besoin d'être modifiés.

### Côté worker : le workflow parent

```go
type StepStatus struct {
	Workflow string `json:"workflow"`
	Status   string `json:"status"` // pending | running | succeeded | failed | skipped
	Error    string `json:"error,omitempty"`
}

// SyncPlan : ce que le serveur calcule avec Plan(). Un champ nil = étape non lancée.
type SyncPlan struct {
	SwitchBranch *contracts.SwitchBranchInput
	CopyTf       *contracts.CopyTfstateAndTfvarsInput
	GitPull      *contracts.GitPullInput
}

func UpdateWorkspaceWorkflow(ctx workflow.Context, p SyncPlan) ([]StepStatus, error) {
	type step struct{ name string; input any }
	var steps []step
	if p.SwitchBranch != nil { steps = append(steps, step{contracts.SwitchBranchWorkflow, *p.SwitchBranch}) }
	if p.CopyTf != nil       { steps = append(steps, step{contracts.CopyTfstateAndTfvarsWorkflow, *p.CopyTf}) }
	if p.GitPull != nil      { steps = append(steps, step{contracts.GitPullWorkflow, *p.GitPull}) }

	progress := make([]StepStatus, len(steps))
	for i, s := range steps {
		progress[i] = StepStatus{Workflow: s.name, Status: "pending"}
	}
	// Le serveur lit l'avancement ici, à tout moment, sans attendre la fin du workflow.
	if err := workflow.SetQueryHandler(ctx, "progress", func() ([]StepStatus, error) {
		return progress, nil
	}); err != nil {
		return nil, err
	}

	for i, s := range steps {
		progress[i].Status = "running"
		cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
			WorkflowID: workflow.GetInfo(ctx).WorkflowExecution.ID + "-" + s.name,
		})
		if err := workflow.ExecuteChildWorkflow(cctx, s.name, s.input).Get(ctx, nil); err != nil {
			progress[i].Status, progress[i].Error = "failed", err.Error()
			for j := i + 1; j < len(steps); j++ {
				progress[j].Status = "skipped"
			}
			return progress, err
		}
		progress[i].Status = "succeeded"
	}
	return progress, nil
}
```

### Côté serveur

```go
// POST : on lance le workflow parent et on répond tout de suite
opID := fmt.Sprintf("%s-sync-%d", after.ID, time.Now().UnixNano())
_, err = h.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
	ID: opID, TaskQueue: taskQueue,
}, "UpdateWorkspaceWorkflow", plan)
// → 202 {"operationId": opID}

// GET /workspaces/{id}/operations/{opId}
desc, err := h.temporal.DescribeWorkflowExecution(ctx, opID, "")
status := desc.WorkflowExecutionInfo.Status // RUNNING, COMPLETED, FAILED...

resp, err := h.temporal.QueryWorkflow(ctx, opID, "", "progress")
var steps []StepStatus
_ = resp.Get(&steps)
// → 200 {"status": "RUNNING", "steps": [...]}
```

Si le client doit être notifié au lieu de revenir interroger le serveur, Huma permet de faire du SSE (package `huma/v2/sse`). L'endpoint SSE interroge Temporal toutes les quelques secondes et envoie un événement à chaque changement d'état. Côté Temporal, rien ne change.

## Et les logs ?

Ils servent à autre chose. Le statut et les erreurs se lisent dans Temporal ; les logs servent à voir **la sortie de git** pendant l'exécution. Si tu veux afficher cette sortie à l'utilisateur, l'activité peut envoyer ses dernières lignes avec `activity.RecordHeartbeat(ctx, lastLines)`. Tu peux aussi les écrire dans un stockage de logs indexé par l'ID du workflow, que le serveur relit. Évite en revanche de déduire le succès ou l'échec en analysant un fichier de log : c'est fragile, et Temporal te donne déjà l'information de façon fiable.

## Points d'attention

- **Requêtes concurrentes :** avec un ID d'opération unique à chaque requête, deux mises à jour du même workspace peuvent tourner en même temps. Si tu veux l'interdire, utilise un ID fixe par workspace (`<id>-sync`). Temporal refusera alors un 2e démarrage tant que le premier n'est pas terminé, et tu renvoies un `409`.
- **Query sur un workflow terminé :** elle fonctionne pendant toute la durée de rétention de ton namespace, à condition qu'un worker tourne pour y répondre. Comme le workflow parent renvoie aussi `progress` comme résultat, tu peux le lire même sans worker, avec `GetWorkflow(...).Get(ctx, &steps)`.
- **Message d'erreur :** `err.Error()` sur une erreur de workflow enfant contient tout l'empilement d'erreurs Temporal. Pour renvoyer un message propre à l'utilisateur, récupère le `*temporal.ApplicationError` avec `errors.As` et prends seulement son message.

Si tu veux, j'intègre ça au projet du zip (workflow parent, endpoint `GET` et tests avec `testsuite`).

---
J'intègre tout ça dans le projet : un workflow parent côté worker, un `POST` qui répond `202` avec un identifiant d'opération, une route `GET` séparée, et les tests unitaires pour chaque couche.

Il y a un fichier mal formaté ; je le corrige.

J'ai intégré la route `GET` dans **wsync.zip**. Les 12 tests de la logique serveur passent : stratégie, démarrage du workflow et calcul du statut. Les tests du handler (`humatest`), de l'adaptateur Temporal et du workflow parent (`testsuite`) sont écrits, mais je n'ai pas pu les lancer ici, faute d'accès aux modules Go. Lance `go mod tidy && go test ./...` chez toi.

## Les deux routes

**`POST /workspaces/{id}/sync`**
- Le comportement existant ne change pas : lecture du workspace, mise à jour en base, calcul de la stratégie.
- Ce qui change : la route démarre le workflow parent puis répond tout de suite `202`, sans attendre la fin.
- Elle renvoie `{"operationId": "ws1-sync-…"}` et un en-tête `Location` qui pointe vers la route `GET`.

**`GET /workspaces/{id}/operations/{operationId}`** (nouvelle) :
```json
{
  "operationId": "ws1-sync-1733497000",
  "status": "failed",
  "error": "CopyTfstateAndTfvarsWorkflow: tfstate introuvable",
  "steps": [
    {"workflow": "SwitchBranchWorkflow", "status": "succeeded"},
    {"workflow": "CopyTfstateAndTfvarsWorkflow", "status": "failed", "error": "tfstate introuvable"},
    {"workflow": "GitPullWorkflow", "status": "skipped"}
  ]
}
```

Le statut global vaut `running`, `succeeded` ou `failed`. Chaque étape vaut `pending`, `running`, `succeeded`, `failed` ou `skipped`.

## Comment la route GET lit l'état

- **Workflow en cours :** elle interroge la query `progress` du workflow parent, ce qui donne l'avancement en direct.
- **Workflow terminé :** elle lit le résultat du workflow, que Temporal conserve. Pas besoin d'un worker en marche pour ça.
- **Où vivent les erreurs :** le workflow parent ne passe jamais en échec quand une étape échoue. Il enregistre l'erreur dans le résultat de l'étape concernée et ne lance pas les étapes suivantes. C'est ce qui rend le résultat toujours lisible. En contrepartie, l'interface de Temporal affiche « Completed » même si une étape a échoué : le vrai statut se lit dans le résultat.
- **Message d'erreur lisible :** le message renvoyé est celui de l'erreur métier (`ApplicationError`), pas toute la chaîne d'erreurs Temporal.
- **Sécurité :** un `operationId` qui n'appartient pas au workspace de l'URL renvoie `404`, sans interroger Temporal.

## Ce que couvrent les tests

- **Logique serveur (`wsync`) :**
  - le plan envoyé au workflow parent, avec un test de non-régression quand rien ne change ;
  - le statut calculé pour chaque cas : en cours, succès, étape en échec, workflow terminé de force, timeout ;
  - le refus d'un `operationId` d'un autre workspace.
- **Handlers (`httpapi`) :** `202` avec l'en-tête `Location`, puis `200`, `404` et `500` sur la route `GET`, et le contenu JSON renvoyé.
- **Workflow parent :** tous les workflows réussissent ; une étape échoue et les suivantes passent en `skipped` ; un seul pull dans le cas historique ; et la query interrogée **pendant** l'exécution, grâce à une activité mockée qui dure 10 minutes en temps simulé.

## Pour l'intégrer à ton code

1. **Côté worker :** ajoute `update_workspace.go` et enregistre-le. Tes 3 workflows existants deviennent ses workflows enfants et ne changent pas.
2. **Côté serveur :** ton handler d'update remplace la boucle bloquante par `Start` et répond `202`. Ajoute ensuite `operations.go` pour la route `GET`.
3. **Le client HTTP** doit maintenant interroger régulièrement la route `GET` au lieu d'attendre la réponse du `POST`. C'est le seul changement visible côté utilisateur.

---

helper

cmd shell
```shell
find . -name go.mod -not -path '*/vendor/*' -execdir go mod tidy \;
```
