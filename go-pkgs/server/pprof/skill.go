package pprof

import (
	_ "embed"
	"fmt"
	"io"
	"strings"
)

//go:embed SKILL.md
var skillMarkdown string

// SkillOptions selects the command shown in the embedded profiling guide.
type SkillOptions struct {
	CommandPrefix string
}

// WriteSkill writes the embedded guide with its command examples resolved.
func WriteSkill(w io.Writer, opts SkillOptions) error {
	command := strings.TrimSpace(opts.CommandPrefix)
	if command == "" || strings.ContainsAny(command, "\r\n") {
		return fmt.Errorf("pprof skill requires a single-line command prefix")
	}
	_, err := io.WriteString(w, strings.ReplaceAll(skillMarkdown, "__PPROF_CLI__", command))
	return err
}
