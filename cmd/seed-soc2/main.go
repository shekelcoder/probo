// Command seed-soc2 bootstraps and migrates an SOC 2 evidence package into a
// running Probo deployment, and supports exporting the seeded state for later
// migration to a different deployment.
//
// Subcommands:
//
//	bootstrap         Sign in as admin, create the SOC 2 organisation, mint a
//	                  personal API key, write state.json.
//	import-framework  Multipart-upload a framework JSON (e.g. SOC2.json) and
//	                  remember the framework + control IDs in state.json.
//	import-evidence   Walk an evidence manifest, create a measure per entry,
//	                  link it to the listed controls, then upload every file
//	                  (or every file inside a composite directory).
//	export            Pull every framework / control / measure / evidence row
//	                  from the deployment, download each evidence binary, and
//	                  write a tarball at exports/probo-soc2-<ts>.tgz.
//
// All state lives in `state.json` next to the binary. Re-running each command
// is safe — already-imported records are detected and skipped.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "seed-soc2: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		usage()
		return fmt.Errorf("missing subcommand")
	}

	ctx := context.Background()
	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "bootstrap":
		return cmdBootstrap(ctx, args)
	case "import-framework":
		return cmdImportFramework(ctx, args)
	case "import-evidence":
		return cmdImportEvidence(ctx, args)
	case "export":
		return cmdExport(ctx, args)
	case "-h", "--help", "help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown subcommand: %s", sub)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `seed-soc2 - migrate SOC 2 evidence into a Probo deployment.

Usage:
  seed-soc2 <subcommand> [flags]

Subcommands:
  bootstrap         create org + personal API key, save state.json
  import-framework  upload a framework JSON (e.g. SOC2.json)
  import-evidence   upload evidence files described by a manifest
  export            dump current org state to a tarball

Run "seed-soc2 <subcommand> --help" for flags.`)
}

// flagSet wraps flag.NewFlagSet with consistent error handling.
func flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}
