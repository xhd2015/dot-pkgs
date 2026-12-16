package pprof

import (
	"fmt"
	"strings"
)

// Help renders the shared action help. The caller supplies connection options.
func Help(command, action string) string {
	if action != "" {
		syntax, description := actionHelp(action)
		return fmt.Sprintf("Usage: %s %s [options]\n\n%s\n\n", command, syntax, description)
	}
	var help strings.Builder
	fmt.Fprintf(&help, "Usage: %s <subcommand> [options]\n       %s --skill\n\n", command, command)
	help.WriteString("Inspect or change the running server's pprof switch, or download a profile.\n")
	help.WriteString("The server starts disabled unless launched with --pprof.\n\nSubcommands:\n")
	for _, action := range Actions() {
		syntax, description := actionHelp(action)
		fmt.Fprintf(&help, "  %-32s %s\n", syntax, description)
	}
	help.WriteString("\nOptions:\n")
	help.WriteString("  --skill        print the CPU and memory spike analysis guide\n")
	help.WriteString("  --out FILE     profile destination (default <kind>.pb.gz, or trace.out)\n")
	help.WriteString("  --seconds N    CPU or trace duration; heap or allocs delta interval\n\n")
	return help.String()
}

func actionHelp(action string) (syntax, description string) {
	switch action {
	case "status":
		return action, "Show whether pprof is enabled."
	case "enable":
		return action, "Enable pprof for this server launch."
	case "disable":
		return action, "Disable pprof for this server launch."
	case "cpu":
		return "cpu [--seconds N] [--out FILE]", "Download a CPU profile."
	case "trace":
		return "trace [--seconds N] [--out FILE]", "Download an execution trace."
	case "heap", "allocs":
		return action + " [--seconds N] [--out FILE]", "Download a " + action + " profile. Use --seconds for a delta."
	case "cmdline":
		return action, "Print the running server's command line."
	default:
		return action + " [--out FILE]", "Download a " + action + " profile."
	}
}
