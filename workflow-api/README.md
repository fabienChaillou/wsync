# workflow-api

Exemple d'API Huma + GORM + Temporal. L'API lance des workflows, dont le code vit dans une autre application.

```
cmd/api/main.go        humacli, rien d'autre
config.yaml            configuration, sans secret
contracts/             contrat partagé avec le worker (StartInput)
internal/
  app/                 assemble les dépendances, démarre et arrête le serveur
  namespace/ action/   CRUD simple : handler + repository
  variable/ workflow/  règles métier : service + interfaces + adaptateurs
  platform/            config, vault, database, temporal, auth, httpx (middlewares)
```

## Tables

| Table | Contenu |
|---|---|
| `namespace` | nom du namespace Temporal et sa task queue |
| `action` | nom public → type de workflow dans le worker |
| `variable` | clé/valeur par namespace ; pour un secret, seulement le chemin Vault |
| `workflow` | demandes de lancement : `pending` ou `started` |

## Démarrer

```
make up seed migrate
temporal server start-dev --namespace team-a   # autre terminal
make run                                       # documentation : http://localhost:8888/docs
```

```
U=http://localhost:8888/v2
ADMIN="Authorization: Bearer admin-token-0123456789"
TEAM="Authorization: Bearer team-a-token-0123456789"
curl -H "$ADMIN" --json '{"name":"team-a","taskQueue":"team-a-main"}' $U/namespaces
curl -H "$ADMIN" --json '{"name":"deploy","workflowType":"Deploy"}' $U/actions
curl -H "$TEAM" -X PUT --json '{"value":"hush","secret":true}' $U/namespaces/team-a/variables/TOKEN
curl -H "$TEAM" --json '{"action":"deploy","params":{"ref":"main"}}' $U/namespaces/team-a/workflows
```

## Middlewares

Dans l'ordre : identifiant de requête, journal d'accès, reprise après panique (`net/http`), puis authentification (Huma).

L'authentification refuse par défaut. Une route est ouverte seulement avec `Security: auth.Public`, et réservée à l'administrateur avec `auth.AdminOnly`. Un token d'équipe n'accède qu'aux routes de son `{namespace}`.

## Vault en production

Renseignez `vault.roleId` et passez le `secret_id` dans `VAULT_SECRET_ID`. Politique minimale :

```hcl
path "secret/data/workflow-api/*" { capabilities = ["read"] }
path "secret/data/namespaces/*"   { capabilities = ["create", "update"] }
```

L'API écrit les secrets des équipes mais ne peut pas les relire. Le worker a besoin de `read` sur `secret/data/namespaces/*` ; la valeur est sous la clé `value`.

## Limites

- Le mot de passe de la base et les tokens d'API sont lus au démarrage : une rotation demande un redémarrage.
- `migrate` utilise `AutoMigrate`, pratique pour l'exemple. Sur une base existante, préférez des migrations SQL versionnées (goose, atlas).
- `started` signifie « accepté par Temporal », pas « terminé ».
- L'API ne crée pas le namespace côté Temporal.
