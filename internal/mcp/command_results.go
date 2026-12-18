package mcp

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/TheJumpCloud/jc-cli/internal/command"
)

// commandResultFieldCap bounds each long text field of a command result
// (stdout, stderr, and the script body in `command`) in MCP responses.
//
// The search endpoint returns full output, and a command's script body rides
// along on every result: one health-check result was 26 KB of output plus a
// script body of similar size. Uncapped, a handful of results — or a single
// large one — exceeds maxResultBytes, and the tool fails outright, so an agent
// could not even read the exit codes. The CLI is not capped.
//
// This is the starting cap. JSON escapes <, > and & (and control characters
// such as ANSI colour codes) to six bytes each, so the same cap can encode to
// several times its size; commandResultsResult halves the cap until the
// response fits, down to commandResultMinFieldCap.
const (
	commandResultFieldCap    = 2000
	commandResultMinFieldCap = 125
)

var commandResultCappedFields = []string{"stdout", "stderr", "command"}

// commandResultsResult builds the commands_results response: the list
// envelope with each result's long fields capped, plus any warnings from the
// lookup (e.g. a device whose hostname could not be read, which is why its
// `system` shows an ID). The cap shrinks until the response, encoded as
// jsonResult encodes it, fits in maxResultBytes; if it still does not fit at
// the smallest cap, it is returned as is and jsonResult refuses it.
func commandResultsResult(results *command.Results) map[string]any {
	for limit := commandResultFieldCap; ; limit /= 2 {
		env := commandResultsEnvelope(results, limit)
		if limit/2 < commandResultMinFieldCap {
			return env
		}
		if b, err := json.MarshalIndent(env, "", "  "); err == nil && len(b) <= maxResultBytes {
			return env
		}
	}
}

func commandResultsEnvelope(results *command.Results, limit int) map[string]any {
	rows := make([]json.RawMessage, 0, len(results.Data))
	for _, raw := range results.Data {
		rows = append(rows, capCommandResult(raw, limit))
	}
	env := map[string]any{
		"data":     rows,
		"returned": len(rows),
		"total":    results.Total,
	}
	if len(results.Warnings) > 0 {
		env["warnings"] = results.Warnings
	}
	return env
}

// capCommandResult shortens each capped field longer than limit bytes to its
// start and end, with a marker in between, and records the original size in
// <field>Bytes and <field>Truncated, so an agent knows the text is partial and
// where to get the rest.
func capCommandResult(raw json.RawMessage, limit int) json.RawMessage {
	var row map[string]json.RawMessage
	if err := json.Unmarshal(raw, &row); err != nil {
		return raw
	}
	changed := false
	for _, field := range commandResultCappedFields {
		var text string
		if json.Unmarshal(row[field], &text) != nil || len(text) <= limit {
			continue
		}
		half := limit / 2
		head := text[:runeStart(text, half)]
		tail := text[runeStart(text, len(text)-half):]
		capped := fmt.Sprintf("%s\n…[%d bytes omitted; `jc commands results` shows the full text]…\n%s",
			head, len(text)-len(head)-len(tail), tail)
		row[field], _ = json.Marshal(capped)
		row[field+"Truncated"] = json.RawMessage("true")
		row[field+"Bytes"], _ = json.Marshal(len(text))
		changed = true
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(row)
	if err != nil {
		return raw
	}
	return out
}

// runeStart moves i back to the start of the UTF-8 sequence it falls in, so
// a cut never splits a character.
func runeStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}
