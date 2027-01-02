package cli

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/stubbies/menger/internal/config"
	d "github.com/stubbies/menger/internal/diagnostics"
)

const help = `menger --help | --version
menger config validate --config FILE
menger init --config FILE
menger benchmark validate --config FILE --project ID --manifest FILE --dataset FILE --inputs DIR --answers DIR

Local commands require --config FILE and an initialized database:
  project register --root DIR --name NAME
  discover --root DIR [--project ID]
  daemon
Project commands also require --project ID:
  provider enable --file GRANT
  provider disable --pin SHA256
  infer --grant FILE --prompt FILE --artifact NEW_FILE --max-output-tokens N [--format text]
    (--label LABEL --check-label CHECK | --task ID)
  skill register --file FILE
  skill list
  skill resolve --id ID --version VERSION
  skill remove --id ID --version VERSION
  skill generate --id ID --version VERSION --target codex|claude-code
    [--dir PLUGINS --operations FILE] [--dest SKILLS_DIR]
  mcp serve [--dir DIR --operations FILE]
  mcp chatgpt --dir DIR --operations FILE --access FILE
  plugin list --dir DIR
  plugin enable --dir DIR --pin SHA256 --grant ACTION[,ACTION...]
  plugin disable --pin SHA256
  plugin run --dir DIR --pin SHA256 --action ACTION [--input FILE] [--timeout DURATION]
    (--label LABEL --check-label CHECK | --task ID) [--artifact FILE]
  benchmark report --study ID [--baseline NAME] [--format text|json]
  hook --source codex|claude-code --run ID
  run [--hooks v1] (--label LABEL --check-label CHECK | --task ID) [--artifact FILE] -- PROGRAM [ARG...]
  verify --run ID --verifier NAME [--artifact FILE] -- PROGRAM [ARG...]
  observe --source codex --link mcp
  observe --source codex|claude-code|gemini (--label LABEL --check-label CHECK | --task ID) [--artifact FILE]
  inspect --run ID
  history [--after CURSOR] [--limit N]
  reconcile --run ID
  charge --step ID --price FILE
  proposals [--from RFC3339] [--until RFC3339] [--plan -]
  operations --input-limit N [--fingerprints -] [--from RFC3339] [--until RFC3339] [--format text|json]
  retries [--from RFC3339] [--until RFC3339] [--format text|json]
  usage [--from RFC3339] [--until RFC3339] [--format text|json]
  export --format jsonl
  purge [--confirm ID]

Run and verify accept --cwd DIR within the project, --timeout DURATION
and --pass-env NAME,NAME before --. Artifact paths are relative to DIR.
Only run trusted commands. Observe reads JSONL from stdin.`

func Run(args []string, out, errOut io.Writer, version string, initialize func() (int, error)) int {
	if len(args) == 1 {
		switch args[0] {
		case "--help":
			fmt.Fprintln(out, help)
			return 0
		case "--version":
			fmt.Fprintln(out, version)
			return 0
		}
	}
	if len(args) > 0 {
		// Exit 2 and stdout can be control signals in native hook protocols.
		// Never send decisions or propagate a passive recording failure.
		if args[0] == "hook" {
			execute(commands["hook"], args, io.Discard, io.Discard)
			return 0
		}
		if len(args) > 1 {
			var group map[string]command
			switch args[0] {
			case "provider":
				group = providerCommands
			case "plugin":
				group = pluginCommands
			case "mcp":
				group = mcpCommands
			case "skill":
				group = skillCommands
			}
			if spec, ok := group[args[1]]; ok {
				return execute(spec, append([]string{args[0]}, args[2:]...), out, errOut)
			}
		}
		if args[0] == "benchmark" {
			if len(args) > 1 && args[1] == "report" {
				return execute(command{"project study baseline format", false, false, benchmarkReport}, append([]string{"benchmark"}, args[2:]...), out, errOut)
			}
			return validateBenchmark(args[1:], out, errOut)
		}
		if spec, ok := commands[args[0]]; ok {
			return execute(spec, args, out, errOut)
		}
	}
	op := "dispatch"
	switch {
	case len(args) == 4 && args[0] == "config" && args[1] == "validate":
		op = "validate"
	case len(args) == 3 && args[0] == "init":
		op = "init"
	}
	if op == "dispatch" || args[len(args)-2] != "--config" || args[len(args)-1] == "" {
		return d.Report(errOut, slog.LevelInfo, "dispatch", d.New(d.Usage, nil))
	}
	cfg, err := load(args[len(args)-1])
	if err == nil {
		if op == "init" {
			var rev int
			rev, err = initialize()
			if err == nil {
				fmt.Fprintf(out, "schema revision %d\n", rev)
			}
		} else {
			fmt.Fprintln(out, "configuration valid")
		}
	}
	return d.Report(errOut, cfg.Level, op, err)
}

func load(path string) (config.Settings, error) {
	// Nonblocking open prevents a FIFO from hanging validation.
	f, e := regularFile(path)
	if e != nil {
		return config.Settings{}, e
	}
	defer f.Close()
	return config.Decode(f)
}
