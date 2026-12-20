package main

import "testing"

func TestTabBarSettingOffersModes(t *testing.T) {
	a := &app{lang: "en"}
	title, labels, values, initial := a.settingOptions("/tabbar")
	if title != "Tab bar" || initial != 0 || len(values) != 3 || values[0] != "auto" || values[1] != "show" || values[2] != "hide" || len(labels) != 3 {
		t.Fatalf("tab bar setting = %q, %v, %v, initial %d", title, labels, values, initial)
	}
	if a.tabBarModeLabel() != "Auto" {
		t.Fatalf("default mode label=%q", a.tabBarModeLabel())
	}
}

func TestSettingsMenuExcludesUIOptions(t *testing.T) {
	a := &app{lang: "en"}
	uiCommands := map[string]bool{"/lang": true, "/theme": true, "/set": true, "/scrollbar": true, "/tabbar": true, "/clean": true}
	for _, item := range a.settingsChoices() {
		if uiCommands[item.Search] {
			t.Fatalf("UI option %q should be under Space u", item.Search)
		}
	}
}
