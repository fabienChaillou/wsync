Bien noté, et ça change une règle : une valeur comme `{x[9}` ne doit ni échouer ni être modifiée. J'adapte le code et je règle aussi le téléchargement des dépendances, qui vient d'échouer.

`proxy.golang.org` est refusé par les réglages réseau de la session. Les dépendances sont publiées officiellement sur GitHub : j'essaie par là.

Tous les tests passent. Compiler Terraform ici est hors de portée, donc je vérifie l'appel à `fmt` dans son code source et je regarde une sortie réelle.

Voici le module : il convertit les valeurs Python de ta table, écrit `variables.tfvars` et le formate avec `terraform fmt`.

Les tests unitaires passent (environ 90 % de couverture). En revanche, **je n'ai pas pu lancer le vrai `terraform fmt`**, car Terraform n'est pas installable ici. Un test d'intégration est prêt et se lancera chez toi si `terraform` est dans le `PATH`.

Remplace le nom de module `github.com/example/tfvars` par le tien, puis :

```bash
go mod tidy && go test ./...
```

## Utilisation dans ton activité Temporal

```go
func (a *Activities) WriteTfvars(ctx context.Context, dir string) (string, error) {
	var vars []tfvars.Variable
	if err := a.DB.WithContext(ctx).Table("variables").
		Select("name", "value").Find(&vars).Error; err != nil {
		return "", err
	}
	return tfvars.Write(ctx, dir, vars, tfvars.TerraformFmt)
}
```

- **Formatage actuel :** passe les valeurs brutes de la base. Le module remplace ton formatage `Name = value`.
- **Secrets :** lis la base dans l'activité, comme ici. Des variables passées en paramètre seraient enregistrées dans l'historique Temporal.
- **Tests :** `terraform fmt` est passé en paramètre, donc tu peux le remplacer par une fausse fonction.

## Conversion des valeurs

| En base | Dans `variables.tfvars` |
|---|---|
| `True` / `None` | `true` / `null` |
| `(80, 443)` | `[80, 443]` |
| `{'env': 'prod'}` | `{ env = "prod" }` |
| `eu-west-1` | `"eu-west-1"` |
| `ab{}[]cd` | `"ab{}[]cd"` |

## Tes secrets
Les caractères `{}[]` sont écrits tels quels. Seuls `"`, `\`, les retours à la ligne, `${` et `%{` sont échappés, car la syntaxe Terraform l'exige. Terraform retrouve bien le secret d'origine : je l'ai testé sur 13 secrets, relus avec la bibliothèque HCL qu'il utilise.

## À savoir
- **Secret ambigu :** un secret qui est exactement un littéral Python valide, comme `[123]`, `{}` ou `True`, sera converti. Pour l'éviter, stocke-le entre guillemets : `'[123]'`.
- **Liste ou dictionnaire mal formé :** il devient une chaîne, sans erreur, pour ne jamais bloquer un secret. C'est Terraform qui signalera l'erreur si la variable est typée.
- **Chargement :** Terraform ne charge pas `variables.tfvars` tout seul. Utilise `terraform plan -var-file=variables.tfvars`.

---

Je pars sur du JSON, lu par la bibliothèque standard de Go, donc sans dépendance en plus.

J'ai mis les jeux de tests dans un fichier JSON, `cases.json`, avec un test qui génère et affiche un `variables.tfvars` pour chacun. Les quatre jeux passent : types simples, listes et tuples, dictionnaire imbriqué, secrets.

Place les fichiers ainsi :

```shell
tfvars/
├── cases_test.go
└── testdata/
    └── cases.json
```

Puis lance :

```bash
go test -run TestCases -v
```

Par exemple, le jeu « secrets » affiche :

```hcl
secret_a = "ab{}[]cd"
secret_b = "{x[9}]$"
secret_c = "[p4ss{w0rd}]"
secret_d = "a\"b\\c$${d}"
secret_e = "[123]"
```

**Nettoyage :** chaque `variables.tfvars` est créé dans `/tmp`, puis Go le supprime à la fin du test, même en cas d'échec. J'ai vérifié qu'il ne reste rien.

**Ajouter un jeu :** ajoute un bloc dans `cases.json`, sans toucher au code Go :

```json
{
  "name": "mon cas",
  "variables": [
    { "name": "ports", "value": "(80, 443)" }
  ],
  "want": ["ports = [80, 443]"]
}
```

- **`want` est facultatif :** sans lui, le test affiche le rendu sans le vérifier. Avec lui, il compare ligne par ligne, les variables étant triées par nom.
- **Échappement JSON :** dans `value`, écris `\"` pour un guillemet et `\\` pour un antislash.
- **Pas de vrais secrets :** ce fichier sera sûrement commité et `-v` affiche les valeurs.

Le test utilise `terraform fmt` si `terraform` est dans ton `PATH`. Sinon, il formate avec la bibliothèque HCL, et c'est ce qui s'est passé ici : le rendu avec le vrai `terraform fmt` reste donc à confirmer chez toi.

---

Voici la version générique. Go ne permet pas d'accéder à `v.Name` sur un type générique `T`, même si toutes tes structures ont ce champ. On passe donc une petite fonction qui indique où lire le nom et la valeur :

```go
func toTfvars[T any](items []T, convert func(T) tfvars.Variable) []tfvars.Variable {
	out := make([]tfvars.Variable, 0, len(items))
	for _, item := range items {
		out = append(out, convert(item))
	}
	return out
}
```

Pour ta structure issue de la base, définis la conversion une seule fois :

```go
func fromDB(v db.Variable) tfvars.Variable {
	return tfvars.Variable{Name: v.Name, Value: v.Value}
}
```

Et dans ton activité :

```go
var vars []db.Variable
if err := a.DB.WithContext(ctx).Find(&vars).Error; err != nil {
	return "", err
}
return tfvars.Write(ctx, dir, toTfvars(vars, fromDB), tfvars.TerraformFmt)
```

Go déduit `T` tout seul, pas besoin d'écrire `toTfvars[db.Variable]`. Si ta requête renvoie des pointeurs (`[]*db.Variable`), `fromDB` doit prendre un `*db.Variable`.

Le test reste simple, sans base de données :

```go
func TestToTfvars(t *testing.T) {
	got := toTfvars([]db.Variable{
		{Name: "region", Value: "eu-west-1", KeyStr: "ignoré"},
	}, fromDB)

	want := []tfvars.Variable{{Name: "region", Value: "eu-west-1"}}
	if !slices.Equal(got, want) {
		t.Errorf("obtenu %v, attendu %v", got, want)
	}
}
```

Je n'ai pas compilé ces extraits, car je n'ai pas ta structure `db.Variable` : adapte son nom et ses champs.

**Mon avis :** le générique vaut le coup si tu as plusieurs structures à convertir. Si `db.Variable` est la seule, la boucle simple de tout à l'heure fait la même chose avec une fonction de moins.

---
## run Write dans une activity temporal

Le problème vient sûrement de l'endroit où tu passes `TerraformFmt`. Temporal sérialise en JSON les arguments d'une activité pour les enregistrer dans l'historique, et une fonction ne peut pas être sérialisée. C'est pour ça que `tfvars.Write` ne peut pas être enregistrée telle quelle comme activité, ni recevoir `TerraformFmt` depuis le workflow.

La solution : la fonction de formatage devient une **dépendance de la structure d'activité**, injectée au démarrage du worker. L'activité ne reçoit que des données simples, ici le dossier. Le module `tfvars` ne change pas.

## L'activité

```go
package activities

import (
	"context"

	"github.com/example/tfvars"
	"gorm.io/gorm"

	"github.com/example/worker/db" // ton module
)

// VariableStore lit les variables. Une interface pour pouvoir la simuler en test.
type VariableStore interface {
	ListVariables(ctx context.Context) ([]db.Variable, error)
}

type TfvarsActivities struct {
	Store  VariableStore
	Format tfvars.Formatter // injecté par le worker, jamais passé par le workflow
}

// Uniquement des champs sérialisables.
type WriteTfvarsInput struct {
	Dir string
}

func (a *TfvarsActivities) WriteTfvars(ctx context.Context, in WriteTfvarsInput) (string, error) {
	vars, err := a.Store.ListVariables(ctx)
	if err != nil {
		return "", err
	}
	return tfvars.Write(ctx, in.Dir, toTfvars(vars, fromDB), a.Format)
}

// GormStore est l'implémentation réelle.
type GormStore struct{ DB *gorm.DB }

func (s GormStore) ListVariables(ctx context.Context) ([]db.Variable, error) {
	var vars []db.Variable
	err := s.DB.WithContext(ctx).Find(&vars).Error
	return vars, err
}
```

Les variables sont lues dans l'activité : les secrets n'apparaissent ainsi ni dans les arguments ni dans l'historique Temporal.

## Le worker

```go
w.RegisterActivity(&activities.TfvarsActivities{
	Store:  activities.GormStore{DB: gormDB},
	Format: tfvars.TerraformFmt,
})
```

Enregistrer un pointeur de structure enregistre toutes ses méthodes exportées. L'activité s'appelle donc `WriteTfvars`.

## Le workflow

```go
ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
	StartToCloseTimeout: time.Minute,
})

var a *activities.TfvarsActivities // nil : sert seulement à référencer la méthode
var path string
err := workflow.ExecuteActivity(ctx, a.WriteTfvars,
	activities.WriteTfvarsInput{Dir: dir}).Get(ctx, &path)
```

## Le test

```go
type fakeStore struct{ vars []db.Variable }

func (f fakeStore) ListVariables(context.Context) ([]db.Variable, error) {
	return f.vars, nil
}

func TestWriteTfvars(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()

	act := &TfvarsActivities{
		Store:  fakeStore{vars: []db.Variable{{Name: "region", Value: "eu-west-1"}}},
		Format: func(context.Context, string) error { return nil }, // pas de terraform
	}
	env.RegisterActivity(act)

	dir := t.TempDir()
	val, err := env.ExecuteActivity(act.WriteTfvars, WriteTfvarsInput{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}

	var path string
	if err := val.Get(&path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if strings.TrimSpace(string(got)) != `region = "eu-west-1"` {
		t.Errorf("contenu : %s", got)
	}
}
```

Je n'ai pas compilé ces extraits, faute d'avoir ton module `db` et ton worker : adapte les imports et les noms.

## Deux points sur le worker
- **Binaire `terraform` :** il doit être dans le `PATH` du worker, donc dans son image Docker si tu l'y fais tourner.
- **Dossier :** le fichier est écrit sur la machine qui exécute l'activité. Si une autre activité lance ensuite `terraform plan`, elle doit tourner sur le même worker, par exemple via une task queue propre à cet hôte ou une session Temporal. Sinon, elle ne trouvera pas `ramen.tfvars`.
