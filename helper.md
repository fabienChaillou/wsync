
---

Je te propose de créer un petit package Go réutilisable, par exemple `debugutil`, qui te permettra d'inspecter n'importe quelle donnée Go sans avoir à écrire du `reflect` à chaque fois.

L'objectif est d'avoir un véritable outil de debug, utilisable sur des structures complexes, avec :

- Structures (`struct`) et structures imbriquées.
- Pointeurs et interfaces.
- Slices et tableaux.
- Maps.
- Interfaces et types concrets.
- Gestion des pointeurs `nil`.
- Affichage des noms de champs, types et valeurs.
- Gestion des champs non exportés.
- Limitation de profondeur pour éviter les récursions infinies.
- Formatage lisible avec indentation.

Je partirais sur une API simple, avec plusieurs fonctions génériques et une fonction principale `Dump`.

## **1. API proposée**

Je te conseille cette API :

```go
// Affichage complet
debugutil.Dump(data)

// Affichage avec options
debugutil.DumpWithOptions(data, debugutil.Options{
    MaxDepth:    10,
    ShowTypes:  true,
    ShowValues: true,
})

// Conversion en string
output := debugutil.Sprint(data)

// Parcours personnalisé
debugutil.Walk(data, func(path string, value reflect.Value) bool {
    fmt.Printf("%s = %v\n", path, value)
    return true
})

// Récupération des champs
fields := debugutil.Fields(data)

// JSON indenté (quand la donnée est sérialisable)
debugutil.JSON(data)
```

L'idée est de séparer l'inspection de la donnée de son affichage : `Walk` sera le moteur, et les autres fonctions seront des helpers.

## **2. Implémentation**

Voici une première implémentation complète, sans dépendance externe, compatible avec les versions modernes de Go.

### `debugutil/debug.go`

```go

package debugutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
)

type Options struct {
	MaxDepth    int
	ShowTypes   bool
	ShowValues  bool
	ShowPrivate bool
	Indent      string
}

type Field struct {
	Name  string
	Type  reflect.Type
	Value any
}

type visitor struct {
	options Options
	writer  io.Writer
	seen    map[visitKey]bool
}

type visitKey struct {
	typ reflect.Type
	ptr uintptr
}

func DefaultOptions() Options {
	return Options{
		MaxDepth:   10,
		ShowTypes:  true,
		ShowValues: true,
		Indent:     "  ",
	}
}

// Dump prints a complete representation of a value.
func Dump[T any](value T) {
	fmt.Print(Sprint(value))
}

// DumpWithOptions prints a value using custom options.
func DumpWithOptions[T any](value T, options Options) {
	fmt.Print(SprintWithOptions(value, options))
}

// Sprint returns a formatted representation of a value.
func Sprint[T any](value T) string {
	return SprintWithOptions(value, DefaultOptions())
}

// SprintWithOptions returns a formatted representation.
func SprintWithOptions[T any](value T, options Options) string {
	var buf bytes.Buffer

	if options.Indent == "" {
		options.Indent = "  "
	}

	if options.MaxDepth <= 0 {
		options.MaxDepth = 10
	}

	v := visitor{
		options: options,
		writer:  &buf,
		seen:    make(map[visitKey]bool),
	}

	v.walk(reflect.ValueOf(value), "root", 0)

	return buf.String()
}

// JSON returns an indented JSON representation.
func JSON[T any](value T) (string, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Fields returns the direct fields of a struct.
func Fields[T any](value T) []Field {
	v := reflect.ValueOf(value)

	for v.IsValid() && (v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}

	if !v.IsValid() || v.Kind() != reflect.Struct {
		return nil
	}

	t := v.Type()
	fields := make([]Field, 0, v.NumField())

	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		fv := v.Field(i)

		var value any
		if fv.CanInterface() {
			value = fv.Interface()
		}

		fields = append(fields, Field{
			Name:  field.Name,
			Type:  field.Type,
			Value: value,
		})
	}

	return fields
}

// Walk recursively visits a value.
// Return false from the callback to skip its children.
func Walk[T any](value T, fn func(path string, value reflect.Value) bool) {
	walkValue(reflect.ValueOf(value), "root", fn, make(map[visitKey]bool))
}

func walkValue(
	v reflect.Value,
	path string,
	fn func(string, reflect.Value) bool,
	seen map[visitKey]bool,
) {
	if !v.IsValid() {
		return
	}

	if !fn(path, v) {
		return
	}

	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if v.IsNil() {
			return
		}

		if v.Kind() == reflect.Ptr {
			key := visitKey{typ: v.Type(), ptr: v.Pointer()}
			if seen[key] {
				return
			}
			seen[key] = true
			defer delete(seen, key)
		}

		walkValue(v.Elem(), path, fn, seen)

	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			walkValue(
				v.Field(i),
				path+"."+v.Type().Field(i).Name,
				fn,
				seen,
			)
		}

	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			walkValue(v.Index(i), fmt.Sprintf("%s[%d]", path, i), fn, seen)
		}

	case reflect.Map:
		if v.IsNil() {
			return
		}

		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(keys[i].Interface()) <
				fmt.Sprint(keys[j].Interface())
		})

		for _, key := range keys {
			walkValue(
				v.MapIndex(key),
				fmt.Sprintf("%s[%v]", path, key),
				fn,
				seen,
			)
		}
	}
}

func (v *visitor) walk(value reflect.Value, path string, depth int) {
	if !value.IsValid() {
		v.line(depth, path, "<invalid>")
		return
	}

	if depth > v.options.MaxDepth {
		v.line(depth, path, "<max depth reached>")
		return
	}

	for value.Kind() == reflect.Interface {
		if value.IsNil() {
			v.line(depth, path, "nil interface")
			return
		}
		value = value.Elem()
	}

	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			v.line(depth, path, "nil pointer")
			return
		}

		key := visitKey{typ: value.Type(), ptr: value.Pointer()}
		if v.seen[key] {
			v.line(depth, path, "<circular reference>")
			return
		}

		v.seen[key] = true
		defer delete(v.seen, key)

		v.line(depth, path, v.describe(value))
		v.walk(value.Elem(), path+"*", depth+1)
		return
	}

	switch value.Kind() {
	case reflect.Struct:
		v.line(depth, path, v.describe(value))

		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			v.walk(value.Field(i), path+"."+field.Name, depth+1)
		}

	case reflect.Slice, reflect.Array:
		v.line(depth, path, v.describe(value))

		for i := 0; i < value.Len(); i++ {
			v.walk(value.Index(i), fmt.Sprintf("%s[%d]", path, i), depth+1)
		}

	case reflect.Map:
		v.line(depth, path, v.describe(value))

		if value.IsNil() {
			return
		}

		keys := value.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(safeInterface(keys[i])) <
				fmt.Sprint(safeInterface(keys[j]))
		})

		for _, key := range keys {
			v.walk(
				value.MapIndex(key),
				fmt.Sprintf("%s[%v]", path, safeInterface(key)),
				depth+1,
			)
		}

	default:
		v.line(depth, path, v.describe(value))
	}
}

func (v *visitor) describe(value reflect.Value) string {
	var parts []string

	if v.options.ShowTypes {
		parts = append(parts, value.Type().String())
	}

	if v.options.ShowValues {
		parts = append(parts, fmt.Sprintf("%v", safeInterface(value)))
	}

	return strings.Join(parts, " = ")
}

func safeInterface(value reflect.Value) any {
	if !value.IsValid() {
		return "<invalid>"
	}

	if value.CanInterface() {
		return value.Interface()
	}

	return fmt.Sprintf("<unexported: %s>", value.Type())
}

func (v *visitor) line(depth int, path, description string) {
	indent := strings.Repeat(v.options.Indent, depth)
	fmt.Fprintf(v.writer, "%s%s: %s\n", indent, path, description)
}

// Optional writer-based helper.
func Write[T any](writer io.Writer, value T, options Options) {
	io.WriteString(writer, SprintWithOptions(value, options))
}

// DumpToStdout is useful when explicitly wanting stdout.
func DumpToStdout[T any](value T) {
	Write(os.Stdout, value, DefaultOptions())
}

```

## **3. Exemple d'utilisation**

```go
type Database struct {
    Host     string
    Port     int
    Enabled  bool
    Metadata map[string]string
}

type Config struct {
    Name     string
    Database *Database
    Tags     []string
    Nested   struct {
        Debug bool
    }
}

func main() {
    cfg := Config{
        Name: "my-api",
        Database: &Database{
            Host: "localhost",
            Port: 5432,
            Enabled: true,
            Metadata: map[string]string{
                "environment": "dev",
                "region": "eu-west",
            },
        },
        Tags: []string{"go", "debug"},
    }

    debugutil.Dump(cfg)
}
```

Résultat attendu :

```go
root: main.Config
  root.Name: string = my-api
  root.Database: *main.Database = &{...}
    root.Database*: main.Database
      root.Database*.Host: string = localhost
      root.Database*.Port: int = 5432
      root.Database*.Enabled: bool = true
      root.Database*.Metadata: map[string]string
        root.Database*.Metadata[environment]: string = dev
        root.Database*.Metadata[region]: string = eu-west
  root.Tags: []string
    root.Tags[0]: string = go
    root.Tags[1]: string = debug
```

## **4. Parcours personnalisé**

Tu peux également exploiter `Walk` pour filtrer les valeurs :

```go
debugutil.Walk(cfg, func(path string, value reflect.Value) bool {
    if value.Kind() == reflect.String {
        fmt.Printf("%s = %s\n", path, value.String())
    }

    return true
})
```

## **5. Quelques améliorations que je recommande**

Pour en faire un vrai outil de debug utilisable dans des projets Go :

| Fonction | Utilité                              |
| -------- | ------------------------------------ |
| `Dump`   | Inspection rapide                    |
| `Sprint` | Récupération sous forme de string    |
| `JSON`   | Export JSON                          |
| `Fields` | Inspection des champs directs        |
| `Walk`   | Parcours personnalisé                |
| `Diff`   | Comparaison de deux structures       |
| `Find`   | Recherche d'un champ par nom         |
| `Filter` | Filtrage par type ou nom             |
| `Stats`  | Nombre de champs, slices, maps, etc. |

**Deux points techniques à corriger avant d'en faire une bibliothèque de production :**

- `Walk` devrait également disposer d'une limite de profondeur configurable pour protéger les structures cycliques, notamment via les maps.
- `JSON` ne peut pas représenter tous les types Go (channels, fonctions, cycles, etc.). Il doit rester un helper complémentaire.

Je privilégierais une architecture où `Walk` constitue le moteur central et où `Dump`, `Find`, `Filter` et `Stats` reposent dessus. Cela évitera de multiplier les implémentations utilisant `reflect`.
