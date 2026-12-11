package main

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/scoutbin/review/internal/app"
	"github.com/scoutbin/spine"
)

//go:embed spine.json
var manifest []byte

func main() {
	env := spine.OSEnv()
	env.OnUsageError = app.OnUsageError(env)
	deps, err := app.OSDeps()
	if err != nil {
		fmt.Fprintln(os.Stderr, "review:", err)
		os.Exit(1)
	}
	os.Exit(app.Run(spine.MustLoad(manifest), env, deps, os.Args[1:]))
}
