package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/acke/ofs-to-ghaw/internal/compiler"
	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

const version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "validate":
		os.Exit(runValidate(os.Args[2:]))
	case "compile":
		os.Exit(runCompile(os.Args[2:]))
	case "version", "--version", "-v":
		fmt.Printf("ofs-to-ghaw %s\n", version)
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `ofs-to-ghaw — Compile Open Factory Spec (v0.2.0) definitions to GitHub Agentic Workflows (gh-aw)

Usage:
  ofs-to-ghaw validate [flags] <factory-dir>
  ofs-to-ghaw compile  [flags] <factory-dir>
  ofs-to-ghaw version

Compile flags:
  --out DIR             Output directory for compiled .md workflows (default: .github/workflows)
  --default-engine ID   Fallback gh-aw engine: claude, codex, copilot, gemini, pi (default: claude)
  --fork-guard          Add same-repo PR guard to all pull_request workflows (default: true)
  --scorers             Also compile scorers/<slug>/scorer.md to workflow_run evaluation workflows
  --prefix STR          Optional filename prefix for generated workflow .md files
  --gh-aw-compile       Run 'gh aw compile' on generated workflows after writing
  --strict              Fail on validation warnings as well as errors`)
}

func runValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	strict := fs.Bool("strict", false, "treat warnings as errors")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	bundle, err := ofs.Load(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	issues := ofs.Validate(bundle)
	for _, iss := range issues {
		fmt.Fprintln(os.Stderr, iss.String())
	}
	if ofs.HasErrors(issues) || (*strict && len(issues) > 0) {
		return 1
	}
	fmt.Printf("OK: %s (workers=%d, automations=%d, runners=%d, skills=%d, scorers=%d)\n",
		bundle.Factory.Name,
		len(bundle.Workers),
		len(bundle.Automations),
		len(bundle.Runners),
		len(bundle.Skills),
		len(bundle.Scorers),
	)
	return 0
}

func runCompile(args []string) int {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	outDir := fs.String("out", ".github/workflows", "output directory for generated gh-aw .md files")
	defaultEngine := fs.String("default-engine", "claude", "fallback gh-aw engine (claude|codex|copilot|gemini|pi)")
	forkGuard := fs.Bool("fork-guard", true, "guard pull_request triggers to same-repo PRs")
	includeScorers := fs.Bool("scorers", false, "compile scorers/ to workflow_run evaluation workflows")
	prefix := fs.String("prefix", "", "filename prefix for generated workflow .md files")
	runGhAw := fs.Bool("gh-aw-compile", false, "run 'gh aw compile' on generated workflows")
	strict := fs.Bool("strict", false, "treat validation warnings as errors")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}

	bundle, err := ofs.Load(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	issues := ofs.Validate(bundle)
	for _, iss := range issues {
		fmt.Fprintln(os.Stderr, iss.String())
	}
	if ofs.HasErrors(issues) || (*strict && len(issues) > 0) {
		return 1
	}

	res, err := compiler.Compile(bundle, compiler.Options{
		DefaultEngine:  *defaultEngine,
		ForkGuard:      *forkGuard,
		IncludeScorers: *includeScorers,
		Prefix:         *prefix,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "compile error: %v\n", err)
		return 1
	}

	if err := compiler.WriteFiles(*outDir, res.Files); err != nil {
		fmt.Fprintf(os.Stderr, "write error: %v\n", err)
		return 1
	}

	for _, d := range res.Diagnostics {
		fmt.Fprintln(os.Stderr, d.String())
	}
	for _, f := range res.Files {
		fmt.Printf("wrote %s\n", filepath.Join(*outDir, f.RelPath))
	}
	if len(res.Skipped) > 0 {
		fmt.Printf("skipped %d:\n", len(res.Skipped))
		for _, s := range res.Skipped {
			fmt.Printf("  %s: %s\n", s.Source, s.Reason)
			// A workflow generated earlier keeps running on GitHub until it is deleted.
			if old := filepath.Join(*outDir, s.RelPath); fileExists(old) {
				fmt.Printf("    %s still exists; delete it and its .lock.yml to stop it running\n", old)
			}
		}
	}

	if *runGhAw {
		wfIDs := make([]string, 0, len(res.Files))
		for _, f := range res.Files {
			if strings.HasSuffix(f.RelPath, ".md") && !strings.Contains(f.RelPath, "/") {
				wfIDs = append(wfIDs, strings.TrimSuffix(f.RelPath, ".md"))
			}
		}
		if len(wfIDs) > 0 {
			cmdArgs := append([]string{"aw", "compile"}, wfIDs...)
			cmd := exec.Command("gh", cmdArgs...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintf(os.Stderr, "gh aw compile failed: %v\n", err)
				return 1
			}
		}
	}

	return 0
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
