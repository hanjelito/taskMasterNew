package executor

import (
	"fmt"
	"strings"
)

// splitCommand splits a command line into arguments following the POSIX
// shell quoting rules:
//   - whitespace separates words;
//   - single quotes keep everything literal, backslashes included;
//   - inside double quotes a backslash only escapes $ ` " \ and newline,
//     and is kept as is before any other character ("\d" stays \d);
//   - outside quotes a backslash escapes the next character;
//   - backslash-newline is a line continuation and is removed.
//
// No expansion ($VAR, globs, pipes...) is done: use `sh -c '...'` for that.
func splitCommand(line string) ([]string, error) {
	var (
		args    []string
		cur     strings.Builder
		inWord  bool
		quote   rune // 0, '\'' or '"'
		escaped bool // after a backslash outside quotes
		dqEsc   bool // after a backslash inside double quotes
	)

	for _, r := range line {
		switch {
		case escaped:
			// backslash-newline is a line continuation: it adds nothing,
			// so it must not start a word by itself.
			if r != '\n' {
				cur.WriteRune(r)
				inWord = true
			}
			escaped = false
		case dqEsc:
			switch r {
			case '$', '`', '"', '\\':
				cur.WriteRune(r)
			case '\n': // line continuation
			default:
				cur.WriteRune('\\')
				cur.WriteRune(r)
			}
			dqEsc = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				dqEsc = true
			default:
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped = true
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				args = append(args, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}

	if quote != 0 {
		return nil, fmt.Errorf("unterminated %c quote in command", quote)
	}
	if escaped {
		return nil, fmt.Errorf("trailing backslash in command")
	}
	if inWord {
		args = append(args, cur.String())
	}
	return args, nil
}
