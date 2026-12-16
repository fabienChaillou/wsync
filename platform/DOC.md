
---

Ça peut avoir un intérêt, mais ton setup paie deux fois pour la même isolation. Les deux niveaux ne servent pas à la même chose, donc je les prends séparément.

**Le namespace par équipe : c'est utile si tu as besoin d'isoler les équipes.**
Il apporte :
- **Des limites de débit et des quotas par équipe.** Une équipe qui lance 10 000 workflows d'un coup ne ralentit pas les autres au niveau du frontend. En self-hosted, ça passe par les limites RPS par namespace dans la dynamic config. Sur Temporal Cloud, les limites d'actions par seconde sont par namespace.
- **Des droits séparés.** Une équipe ne peut pas voir, signaler ou terminer les workflows d'une autre, que ce soit dans l'UI, le CLI ou l'API.
- **Une rétention et des search attributes propres** à chaque équipe.
- **Des Workflow IDs indépendants.** Deux équipes peuvent utiliser `deploy-prod` sans conflit.
- **Une facturation par équipe** sur Temporal Cloud.

En self-hosted, cette isolation reste logique. Tous les namespaces partagent les mêmes services History et Matching et la même base. Une équipe très active peut donc encore peser sur les autres au niveau de la base de données.

**La task queue par équipe à l'intérieur de son namespace ne sert à rien en plus.**
Une task queue existe déjà seulement dans son namespace : `orders` dans le namespace `team-a` et `orders` dans `team-b` sont deux files différentes. Lui donner un nom propre à l'équipe n'ajoute aucune isolation. Ça complique juste la config. Tu peux utiliser le même nom partout, par exemple `workflows`, et ne changer que le namespace.

**Mettre tous les workflows dans tous les namespaces, c'est ça qui coûte cher.**
Un worker se connecte à un seul namespace. Avec N équipes, tu fais donc tourner N jeux de workers qui ont exactement le même code. Ça veut dire :
- N fois plus de pods, de connexions et de pollers, dont la plupart attendent sans rien faire ;
- un déploiement qui doit mettre à jour N groupes de workers. Un groupe resté sur l'ancienne version crée un risque de non-déterminisme ;
- un dimensionnement à faire équipe par équipe.

**Comment trancher**

Si tu as vraiment besoin d'isoler les équipes (droits, quotas, ou un dérapage d'une équipe qui ne doit pas toucher les autres), garde un namespace par équipe et simplifie le reste :
- utilise le même nom de task queue partout ;
- fais tourner un seul binaire worker, déployé une fois par namespace, avec le namespace passé en variable d'environnement ;
- ou, plus économe, un seul process qui ouvre un client et un worker par namespace. Ça marche, mais une panne de ce process touche toutes les équipes.

Si tes équipes passent toutes par ton API et n'utilisent jamais Temporal directement, c'est ton API qui contrôle les droits. Dans ce cas, un seul namespace suffit souvent :
- tu ajoutes un search attribute `Team` pour filtrer et faire le reporting ;
- tu préfixes les Workflow IDs par l'équipe (`team-a/deploy-prod`) ;
- tu limites le débit par équipe dans l'API ;
- tu n'ajoutes une task queue par équipe que si certaines équipes ont besoin de workers dédiés : plus de capacité, des droits différents, ou un accès réseau spécifique.

Pour choisir, demande-toi si tes équipes ont accès à l'UI ou au CLI Temporal. Si oui, les namespaces séparés se justifient pour les droits. Si tout passe par ton API, c'est surtout de la complexité en plus, sauf si tu as déjà vu une équipe saturer le cluster.

---
Je te conseille de **passer à un seul namespace partagé**. L'isolation entre équipes passe alors dans ton API, et Temporal ne sert plus qu'à exécuter. Seuls les admins voient Temporal, donc les namespaces par équipe ne t'apportent presque rien. Avec des équipes inactives pendant des semaines, tu paies en plus des workers qui tournent pour rien.

## Architecture cible

```
Équipes ──► API (/v2) ──► 1 namespace "workflows"
            │                 ├─ task queue "default"  ◄── pool de workers partagé (autoscalé)
            │                 └─ task queue "heavy"    ◄── workers dédiés (optionnel)
            ├─ auth + rate limit par équipe
            ├─ Workflow ID préfixé : team-a/<id>
            └─ Search attribute Team=team-a
```

**1. Un namespace et une task queue par défaut.** Toutes les équipes partagent un pool de workers. Les équipes calmes ne coûtent plus rien et les équipes actives profitent de toute la capacité.

**2. L'identité de l'équipe dans chaque workflow.** L'API doit faire trois choses :
- préfixer le Workflow ID (`team-a/deploy-prod`). Tu gardes ainsi l'indépendance des IDs que te donnaient les namespaces ;
- poser un search attribute `Team` pour filtrer dans l'UI et faire du reporting ;
- vérifier sur chaque signal, query ou cancel que le workflow visé appartient bien à l'équipe qui appelle. Avec le préfixe, il suffit de comparer le début de l'ID.

```go
var teamKey = temporal.NewSearchAttributeKeyKeyword("Team")

func (s *Service) Start(ctx context.Context, team, id string, in any) (client.WorkflowRun, error) {
    return s.temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
        ID:                    team + "/" + id,
        TaskQueue:             s.queueFor(team), // "default" sauf exception
        TypedSearchAttributes: temporal.NewSearchAttributes(teamKey.ValueSet(team)),
    }, "DeployWorkflow", in)
}

func (s *Service) Signal(ctx context.Context, team, id, name string, arg any) error {
    // L'ID est reconstruit à partir de l'équipe authentifiée : une équipe ne peut pas viser l'ID d'une autre
    return s.temporal.SignalWorkflow(ctx, team+"/"+id, "", name, arg)
}
```

Si l'API construit toujours l'ID à partir de l'équipe authentifiée, il n'y a rien à vérifier en plus.

**3. Un rate limit par équipe dans l'API.** C'est ce qui remplace les limites RPS par namespace. Un token bucket par équipe suffit : `golang.org/x/time/rate`, ou Redis si l'API tourne sur plusieurs instances. Tu peux aussi limiter le nombre de workflows en cours par équipe, avec un compteur via `CountWorkflow` et `Team="x" AND ExecutionStatus="Running"`, ou un compteur en base.

**4. Une task queue dédiée seulement pour les gros consommateurs.** Un simple mapping en config suffit :

```go
func (s *Service) queueFor(team string) string {
    if q, ok := s.cfg.DedicatedQueues[team]; ok {
        return q // ex. "heavy"
    }
    return "default"
}
```

Le même binaire worker se lance avec `TASK_QUEUE=heavy` dans un deployment séparé. Le jour où une équipe sature le pool partagé, tu la déplaces sans changer le code.

**5. Des workers qui s'adaptent à la charge.** Fais varier le nombre de workers selon le backlog de la task queue. Sur Kubernetes, KEDA a un scaler Temporal. Sinon, sers-toi des métriques `temporal_workflow_task_schedule_to_start_latency` et `temporal_activity_schedule_to_start_latency` des workers : si cette latence monte, les workers ne suivent pas.

Temporal propose aussi une priorité par task queue et un mécanisme d'équité par clé (`FairnessKey` = équipe). Ça évite qu'une équipe qui lance 5 000 workflows d'un coup bloque la file des autres. La fonction est récente : vérifie qu'elle est disponible sur ta version du serveur et du SDK avant de compter dessus.

## Migration (à caler sur ton passage en /v2)

1. Crée le namespace `workflows` et le search attribute `Team`, puis déploie les workers sur ce namespace.
2. Fais pointer `/v2` vers le nouveau namespace. Les nouveaux workflows y démarrent.
3. Les opérations sur les workflows existants (signal, query, cancel) doivent encore trouver l'ancien namespace. Garde une table de routage temporaire `équipe → ancien namespace` : si le workflow n'est pas trouvé dans le nouveau namespace, l'API essaie l'ancien.
4. Garde les anciens workers jusqu'à ce que les anciens namespaces soient vides. Tu le vois avec `temporal workflow count --namespace team-a --query 'ExecutionStatus="Running"'`.
5. Une fois un namespace vide, coupe ses workers. Garde le namespace en lecture seule le temps de la rétention, puis supprime-le.

Les workflows longs ou infinis (Continue-As-New, polling) ne se videront jamais d'eux-mêmes. Il faudra les arrêter proprement puis les relancer dans le nouveau namespace.

## Ce que tu gagnes et ce que tu perds

Tu gagnes :
- un seul groupe de workers à déployer et à dimensionner ;
- aucune ressource gaspillée pour les équipes inactives ;
- une config bien plus simple.

Tu perds :
- les quotas appliqués par le serveur, que tu remplaces par le rate limit de l'API ;
- le cloisonnement visuel dans l'UI, que tu remplaces par le filtre `Team=` ;
- la possibilité de régler la rétention par équipe. Si une équipe a des contraintes d'audit ou de conformité qui imposent une rétention différente, c'est la seule bonne raison de lui garder un namespace à part.

---

Oops, a typo in NewServer; fixing it, then compiling.

Le code est formaté et la syntaxe est valide. J'ajoute le README, le Makefile et un script de test.

J'ai mis le projet dans `temporal-teams-demo.zip`. Il suit les règles qu'on a vues : un seul namespace `workflows`, une task queue `default` partagée et une queue `heavy` en option. Il y a un seul binaire worker, dont la queue se choisit avec `TASK_QUEUE`. L'API ajoute l'équipe en préfixe des Workflow IDs (`team-a/…`), renseigne le search attribute `Team` et applique un rate limit par équipe.

**Pas testé :** je n'ai pas pu compiler. Le sandbox ne pouvait pas télécharger les modules Go (proxy.golang.org est bloqué). J'ai seulement vérifié le format avec gofmt et la syntaxe, et j'ai relu les appels au SDK à la main. Si `go mod tidy` ou la compilation échoue chez toi, envoie-moi l'erreur.

Pour le lancer, ouvre 5 terminaux (ou des panneaux tmux) :

```bash
make deps          # go mod tidy
make temporal      # start-dev avec --namespace workflows --search-attribute Team=Keyword
make worker        # queue "default"
make worker-heavy  # queue "heavy"
make api           # :8080
```

Ensuite, `make demo` lance un scénario avec `curl`. Ce que tu dois voir :
- team-a et team-b créent chacune `deploy-prod` sans conflit ;
- team-c passe sur la queue `heavy` ;
- relancer le même déploiement renvoie un 409 ;
- chaque équipe ne voit que ses propres workflows ;
- team-a approuve et team-b refuse, avec un signal et une query ;
- un workflow d'une autre équipe renvoie un 404 ;
- la dernière série d'appels renvoie des 429 (rate limit).

Dans l'UI, le favori `http://localhost:8233/namespaces/workflows/workflows?query=Team%3D%22team-a%22` remplace le menu des namespaces.

J'ai utilisé `net/http` de la bibliothèque standard pour que la démo reste courte. Pour ton API, la logique se reprend telle quelle dans des handlers Huma.
