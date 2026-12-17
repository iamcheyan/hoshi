package terminal

import (
	"strings"
	"testing"
)

func TestColonHintsAndExactEntry(t *testing.T) {
	e := &Editor{Suggest: func(query string) []Completion {
		switch query {
		case "/sty":
			return []Completion{{Value: "/style ", Label: "/style [brief|normal]"}}
		case "/style ":
			return []Completion{{Value: "/style brief"}, {Value: "/style normal"}}
		}
		return nil
	}}
	var c commandLine
	c.handle(e, keyText, "sty")
	if line, col := c.render(80); col != 5 || !strings.Contains(line, ":style [brief|normal]") || strings.Contains(line, "/style") {
		t.Fatalf("%q col=%d", line, col)
	}
	c.handle(e, '\t', "")
	if line, _ := c.render(80); !strings.Contains(line, ":style brief") {
		t.Fatal(line)
	}
	c.handle(e, '\t', "")
	c.handle(e, '\t', "")
	if got, closed := c.handle(e, '\r', ""); !closed || got != "/style normal" {
		t.Fatal(got)
	}
	c = commandLine{history: len(e.colonHistory)}
	c.handle(e, keyText, "sty")
	c.handle(e, keyUp, "")
	c.handle(e, keyDown, "")
	if got, _ := c.handle(e, '\r', ""); got != "/sty" {
		t.Fatal(got)
	}
}
