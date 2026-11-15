package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

const commandHelp = `Commands (arguments separated by spaces; use JSON double quotes for spaces/escapes):
SET key value [value-encoding] [key-encoding]  — durable upsert, replaces existing values
GET key [key-encoding]
DELETE key [key-encoding]                    — requires confirmation
SCAN [prefix] [limit] [after-base64] [prefix-encoding]  — limit 1–20
STATS
COMPACT                                     — requires confirmation
HELP
CLEAR                                       — clears console output, never data
Encodings: text (default), json, hex, base64. JSON values must be quoted/escaped as one token.
Examples:
SET user:1001 "{\"name\":\"Alex\",\"age\":21}" json
SET binary ff0001 hex
SET /wA= AAEC base64 base64
GET /wA= base64
SCAN user: 20
Empty value: SET empty ""
No shell expansion, pipelines, single-quote syntax, scripts, or multiline commands.
History is held only in this page. SCAN cursors are exclusive and pages are not snapshots.`

// Tokens are bare words or complete JSON strings. There is no evaluation.
func tokenize(input string) ([]string, error) {
	var tokens []string
	for len(input) > 0 {
		input = strings.TrimLeftFunc(input, unicode.IsSpace)
		if input == "" {
			break
		}
		if len(tokens) >= 6 {
			return nil, fmt.Errorf("too many arguments")
		}
		if input[0] == '"' {
			end := 1
			for end < len(input) {
				if input[end] == '\\' {
					end += 2
					continue
				}
				if input[end] == '"' {
					break
				}
				end++
			}
			if end >= len(input) {
				return nil, fmt.Errorf("unterminated quoted argument")
			}
			if err := validateUnicodeEscapes([]byte(input[:end+1])); err != nil {
				return nil, err
			}
			var word string
			if err := json.Unmarshal([]byte(input[:end+1]), &word); err != nil {
				return nil, fmt.Errorf("invalid JSON string: %w", err)
			}
			tokens = append(tokens, word)
			input = input[end+1:]
			if input != "" && !unicode.IsSpace(rune(input[0])) {
				return nil, fmt.Errorf("expected a space after quoted argument")
			}
		} else {
			end := strings.IndexFunc(input, unicode.IsSpace)
			if end < 0 {
				end = len(input)
			}
			word := input[:end]
			if strings.ContainsAny(word, "\"'`|;") {
				return nil, fmt.Errorf("quote arguments with JSON double quotes; shell syntax is not supported")
			}
			tokens = append(tokens, word)
			input = input[end:]
		}
	}
	return tokens, nil
}
func (s *studio) command(req request) (any, int, error) {
	tokens, err := tokenize(req.Command)
	if err != nil {
		return nil, 0, fail(400, "command", err.Error())
	}
	if len(tokens) == 0 {
		return nil, 0, fail(400, "command", "Enter a command. Type HELP for grammar.")
	}
	cmd := strings.ToUpper(tokens[0])
	args := tokens[1:]
	invalid := func() (any, int, error) {
		return nil, 0, fail(400, "command", "Invalid arguments for "+cmd+". Type HELP for grammar.")
	}
	field := func(i int, encoding string) blob { return blob{encoding, args[i]} }
	encoding := func(i int) string {
		if len(args) > i {
			return args[i]
		}
		return "text"
	}
	switch cmd {
	case "HELP":
		if len(args) != 0 {
			return invalid()
		}
		return map[string]string{"help": commandHelp}, 200, nil
	case "CLEAR":
		if len(args) != 0 {
			return invalid()
		}
		return map[string]bool{"clear": true}, 200, nil
	case "STATS":
		if len(args) != 0 {
			return invalid()
		}
		return s.execute("stats", request{})
	case "COMPACT":
		if len(args) != 0 {
			return invalid()
		}
		return s.execute("compact", request{Confirm: req.Confirm})
	case "GET", "DELETE":
		if len(args) < 1 || len(args) > 2 {
			return invalid()
		}
		op := "read"
		if cmd == "DELETE" {
			op = "delete"
		}
		return s.execute(op, request{Key: field(0, encoding(1)), Confirm: req.Confirm})
	case "SET":
		if len(args) < 2 || len(args) > 4 {
			return invalid()
		}
		return s.execute("write", request{Key: field(0, encoding(3)), Value: field(1, encoding(2)), Mode: "upsert"})
	case "SCAN":
		if len(args) > 4 {
			return invalid()
		}
		scan := request{Prefix: blob{"text", ""}, Limit: 20}
		if len(args) > 0 {
			scan.Prefix = field(0, encoding(3))
		}
		if len(args) > 1 {
			scan.Limit, err = strconv.Atoi(args[1])
			if err != nil || scan.Limit < 1 {
				return invalid()
			}
		}
		if len(args) > 2 {
			scan.After = args[2]
		}
		return s.execute("scan", scan)
	default:
		return nil, 0, fail(400, "command", "Unknown command. Type HELP.")
	}
}
