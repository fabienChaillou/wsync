package main

import (
	"github.com/danielgtaylor/huma/v2/humacli"

	"github.com/example/workflow-api/internal/app"
)

func main() {
	cli := humacli.New(func(hooks humacli.Hooks, opts *app.Options) {
		a := app.New(opts)
		hooks.OnStart(a.Start)
		hooks.OnStop(a.Stop)
	})
	cli.Root().AddCommand(app.MigrateCommand())
	cli.Run()
}
