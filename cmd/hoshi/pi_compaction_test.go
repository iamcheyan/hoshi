package main

import "testing"

func TestECOCompactionBudgetAdaptsToContextWindow(t *testing.T) {
	for _, test := range []struct{ window, reserve, recent int }{{8192, 1024, 2048}, {32768, 4096, 8192}, {0, 2048, 4096}} {
		reserve, recent := ecoCompactionBudget(test.window)
		if reserve != test.reserve || recent != test.recent {
			t.Fatalf("window %d budget = %d/%d, want %d/%d", test.window, reserve, recent, test.reserve, test.recent)
		}
	}
}
