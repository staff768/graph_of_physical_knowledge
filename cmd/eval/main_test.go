package main

import "testing"

func TestMatchRequiresSpecificTerm(t *testing.T) {
	if similar("Сопротивление", "Внутреннее сопротивление") || !similar("Внутреннее сопротивление · r", "Внутреннее сопротивление") {
		t.Fatal("matching a generic term as a specific quantity skews coverage")
	}
}
