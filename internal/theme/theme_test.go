package theme

import (
	"reflect"
	"testing"
)

func TestNamesAndLookup(t *testing.T) {
	names := Names()
	if want := []string{"default", "blue", "kanagawa"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v", names)
	}
	if got, ok := Lookup("  BLUE "); !ok || got.Name != "blue" {
		t.Fatalf("lookup blue = %+v, %v", got, ok)
	}
	if got, ok := Lookup("  KANAGAWA "); !ok || got != Kanagawa() {
		t.Fatalf("lookup kanagawa = %+v, %v", got, ok)
	}
	if got, ok := Lookup("missing"); ok || got.Name != "default" {
		t.Fatalf("unknown lookup = %+v, %v", got, ok)
	}
	if !reflect.DeepEqual(names, Names()) {
		t.Fatal("Names must be stable")
	}
}

func TestSetSwitchesCurrentTheme(t *testing.T) {
	t.Cleanup(func() { Set("default") })
	if !Set("blue") || Current().Name != "blue" {
		t.Fatalf("set blue failed: %+v", Current())
	}
	if Set("nope") || Current().Name != "blue" {
		t.Fatal("unknown theme changed the active palette")
	}
	SetTheme(Default())
	if Current().Name != "default" {
		t.Fatal("SetTheme did not apply")
	}
}

func TestThemesFillEveryRole(t *testing.T) {
	for _, name := range Names() {
		pal, _ := Lookup(name)
		check := func(name, value string) {
			if value == "" {
				t.Errorf("%s: %s is empty", pal.Name, name)
			}
		}
		check("Prompt", pal.Prompt)
		check("UserMessage", pal.UserMessage)
		check("Accent", pal.Accent)
		check("Info", pal.Info)
		check("Muted", pal.Muted)
		check("Success", pal.Success)
		check("Error", pal.Error)
		check("Warning", pal.Warning)
		check("Tool", pal.Tool)
		check("ToolAccent", pal.ToolAccent)
		check("MarkdownMuted", pal.MarkdownMuted)
		check("MarkdownMarker", pal.MarkdownMarker)
		check("MarkdownHeading", pal.MarkdownHeading)
		check("MarkdownLink", pal.MarkdownLink)
		check("MarkdownCode", pal.MarkdownCode)
		check("MarkdownString", pal.MarkdownString)
		check("DiffAdded", pal.DiffAdded)
		check("DiffRemoved", pal.DiffRemoved)
		check("DiffContext", pal.DiffContext)
		check("CursorFG", pal.CursorFG)
		check("CursorBG", pal.CursorBG)
		check("VisualFG", pal.VisualFG)
		check("VisualBG", pal.VisualBG)
		check("SearchHighlight", pal.SearchHighlight)
		check("OverlayFG", pal.OverlayFG)
		check("BadgeFG", pal.BadgeFG)
		check("BadgeBG", pal.BadgeBG)
		check("FocusBG", pal.FocusBG)
		check("ComposerBG", pal.ComposerBG)
		check("ComposerFocusBG", pal.ComposerFocusBG)
		check("ScrollbarTrackBG", pal.ScrollbarTrackBG)
		check("ScrollbarThumbBG", pal.ScrollbarThumbBG)
		if pal.ScrollbarTrackBG == pal.ScrollbarThumbBG {
			t.Errorf("%s: scrollbar track and thumb must differ", pal.Name)
		}
		check("NoticeFG", pal.NoticeFG)
		check("NoticeBG", pal.NoticeBG)
		check("TabInactiveFG", pal.TabInactiveFG)
		check("TabInactiveBG", pal.TabInactiveBG)
		check("TabActiveFG", pal.TabActiveFG)
		check("TabActiveBG", pal.TabActiveBG)
		check("TabFillFG", pal.TabFillFG)
		check("TabControlFG", pal.TabControlFG)
	}
}

func TestBlueIsBlueAndKeepsDefaultIntact(t *testing.T) {
	blue := Blue()
	if blue.MenuBG != blue.Background {
		t.Fatalf("blue menus must match the background: %q != %q", blue.MenuBG, blue.Background)
	}
	if blue.Prompt == Default().Prompt || blue.Accent == Default().Accent || blue.FooterBG == "" {
		t.Fatalf("blue must differ from the default chrome: %+v", blue)
	}
	if Default().FooterBG != "" {
		t.Fatal("default theme must not paint a status bar background")
	}
	if blue.DiffAdded == "" || blue.DiffAdded == Default().DiffAdded {
		t.Fatal("blue should use its own diff colors")
	}
}

func TestSearchUsesThemeSpecificColors(t *testing.T) {
	seen := make(map[string]bool)
	for _, name := range Names() {
		pal, _ := Lookup(name)
		if seen[pal.SearchHighlight] {
			t.Errorf("%s reuses another theme's search palette", name)
		}
		seen[pal.SearchHighlight] = true
	}
}

func TestBlueTabRolesMatchNeovim(t *testing.T) {
	blue := Blue()
	if blue.TabInactiveFG != "38;2;170;170;170" || blue.TabInactiveBG != "48;2;0;0;170" ||
		blue.TabActiveFG != "38;2;95;255;255" || blue.TabActiveBG != "48;2;0;0;135" ||
		blue.TabControlFG != "38;2;255;255;85" || blue.TabFillBG != "48;2;0;0;170" || blue.TabControlBG != "48;2;0;0;170" {
		t.Fatalf("blue tab roles = %+v", blue)
	}
}

func TestScrollbarUsesThemeSpecificColors(t *testing.T) {
	if Default().ScrollbarTrackBG != "48;2;18;18;18" || Default().ScrollbarThumbBG != "48;2;255;255;0" {
		t.Fatal("default scrollbar palette changed unexpectedly")
	}
	if Blue().ScrollbarTrackBG != "48;2;0;0;170" || Blue().ScrollbarThumbBG != "48;2;95;255;255" {
		t.Fatal("blue scrollbar no longer matches blue palette")
	}
}
