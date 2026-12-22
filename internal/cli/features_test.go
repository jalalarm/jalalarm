package cli

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jalalarm/jalalarm/pkg/jm"
	"github.com/spf13/cobra"
)

// TestFeatureList keeps spec/features.md complete: it names every command and
// every app call, and nothing that does not exist.
func TestFeatureList(t *testing.T) {
	b, err := os.ReadFile("../../spec/features.md")
	if err != nil {
		t.Fatal(err)
	}
	root := newRoot(&app{})
	commands := map[string]bool{"jm --version": true}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden {
			return
		}
		for _, s := range c.Commands() {
			walk(s)
		}
		if !c.HasSubCommands() {
			commands[c.CommandPath()] = true
		}
	}
	walk(root)
	calls := (&jm.Service{}).Handlers()

	code := regexp.MustCompile("`([^`]+)`")
	listed := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 7 || strings.HasPrefix(line, "| Function") || strings.HasPrefix(line, "|---") {
			if strings.HasPrefix(line, "| ") && !strings.HasPrefix(line, "| Function") {
				t.Errorf("not 5 columns: %s", line)
			}
			continue
		}
		for _, m := range code.FindAllStringSubmatch(cells[2], -1) {
			if strings.HasPrefix(m[1], "jm ") {
				listed[m[1]] = true
				if !commands[m[1]] {
					t.Errorf("no such command: %s", m[1])
				}
			}
		}
		for _, m := range code.FindAllStringSubmatch(cells[4], -1) {
			listed[m[1]] = true
			if calls[m[1]] == nil {
				t.Errorf("no such app call: %s", m[1])
			}
		}
		for _, m := range code.FindAllStringSubmatch(cells[5], -1) {
			typ, name, _ := strings.Cut(m[1], ".")
			var of any = &jm.Manager{}
			if typ == "Home" {
				of = &jm.Home{}
			}
			if _, ok := reflect.TypeOf(of).MethodByName(name); !ok {
				t.Errorf("no such function: %s", m[1])
			}
		}
		if (strings.TrimSpace(cells[2]) == "" || strings.TrimSpace(cells[3]) == "") && strings.TrimSpace(cells[1]) != "" {
			t.Errorf("say where it is, missing or on purpose: %s", line)
		}
	}
	for c := range commands {
		if !listed[c] {
			t.Errorf("spec/features.md does not list the command %s", c)
		}
	}
	for c := range calls {
		if !listed[c] {
			t.Errorf("spec/features.md does not list the app call %s", c)
		}
	}
}
