package executor

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"sleep 30", []string{"sleep", "30"}},
		{"  sleep   30  ", []string{"sleep", "30"}},
		{`sh -c 'sleep 300 & wait'`, []string{"sh", "-c", "sleep 300 & wait"}},
		{`echo "a \"b\" c"`, []string{"echo", `a "b" c`}},
		{`echo a\ b`, []string{"echo", "a b"}},
		{`echo ''`, []string{"echo", ""}},
		{`echo 'it'"'"'s'`, []string{"echo", "it's"}},
		// Inside double quotes a backslash only escapes $ ` " \ and newline;
		// before any other character it is kept, as in a POSIX shell.
		{`printf "%s" "\d"`, []string{"printf", "%s", `\d`}},
		{`grep -E "^\w+\.log$"`, []string{"grep", "-E", `^\w+\.log$`}},
		{`echo "a\\b"`, []string{"echo", `a\b`}},
		{`echo "cost: \$5"`, []string{"echo", "cost: $5"}},
		{`echo "\` + "`" + `"`, []string{"echo", "`"}},
		{"echo \"a\\\nb\"", []string{"echo", "ab"}},
		// Outside quotes backslash-newline is a line continuation: it adds
		// nothing, so it must not create an empty argument on its own.
		{"echo \\\n foo", []string{"echo", "foo"}},
		{"echo foo \\\n", []string{"echo", "foo"}},
		{"echo a\\\nb", []string{"echo", "ab"}},
		{"echo \\\n\\\n foo", []string{"echo", "foo"}},
		// Inside single quotes a backslash is always literal.
		{`echo '\d \\'`, []string{"echo", `\d \\`}},
	}
	for _, c := range cases {
		got, err := splitCommand(c.in)
		if err != nil {
			t.Errorf("splitCommand(%q) error: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitCommand(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	for _, bad := range []string{`echo 'oops`, `echo "oops`, `echo oops\`} {
		if _, err := splitCommand(bad); err == nil {
			t.Errorf("splitCommand(%q) should fail", bad)
		}
	}
}
