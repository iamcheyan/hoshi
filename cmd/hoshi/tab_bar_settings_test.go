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

func TestSettingsMenuIncludesTabBarOption(t *testing.T) {
	a := &app{lang: "en"}
	for _, item := range a.settingsChoices() {
		if item.Search == "/tabbar" && item.Label == "Tab bar" && item.Right == "Auto" {
			return
		}
	}
	t.Fatal("settings choices lack the tab bar option")
}
