package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readStaticBeta22(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("static/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBeta22DashboardSettingsNotUsedBeforeDeclaration(t *testing.T) {
	js := readStaticBeta22(t, "app.js")
	start := strings.Index(js, "async function loadDashboard()")
	if start < 0 {
		t.Fatal("loadDashboard missing")
	}
	body := js[start:]
	decl := strings.Index(body, "const st = d.settings")
	if decl < 0 {
		t.Fatal("loadDashboard does not declare const st from d.settings")
	}
	use := regexp.MustCompile(`\bst\b`)
	loc := use.FindStringIndex(body)
	if loc == nil {
		t.Fatal("no st use found")
	}
	if loc[0] < decl {
		t.Fatalf("st is used at offset %d before its declaration at %d", loc[0], decl)
	}
	if strings.Count(body, "const st = d.settings") != 1 {
		t.Fatalf("expected one const st declaration, got %d", strings.Count(body, "const st = d.settings"))
	}
}

func TestBeta22ConnectGuideUsesCoinProfile(t *testing.T) {
	js := readStaticBeta22(t, "app.js")
	re := regexp.MustCompile(`(^|[^a-zA-Z])coinProfile\b`)
	if re.FindStringIndex(js) != nil {
		t.Fatal("app.js references undefined coinProfile; Connect guide throws")
	}
	if !strings.Contains(js, "latestCoinProfile && latestCoinProfile.coin") {
		t.Fatal("setup guide should read latestCoinProfile")
	}
}

func TestBeta22MenuAccentsFollowCoin(t *testing.T) {
	css := readStaticBeta22(t, "app.css")
	if !strings.Contains(css, ".switch input:checked + .slider { background: var(--org); }") {
		t.Fatal("checked toggles must use the pool ticker colour")
	}
	if strings.Contains(css, ".switch input:checked + .slider { background: var(--grn); }") {
		t.Fatal("checked toggles still hard-code green")
	}
	if !strings.Contains(css, "--org-rgb: 247, 147, 26;") || !strings.Contains(css, "--org-rgb: 10, 193, 142;") || !strings.Contains(css, "--org-rgb: 0, 136, 255;") {
		t.Fatal("coin rgb accents missing")
	}
	if !strings.Contains(css, ".badge.b-on") {
		t.Fatal("ON badges should have a coin-accent class")
	}
}

func TestBeta22IndexBootInjectsCoin(t *testing.T) {
	src, err := os.ReadFile("index_boot.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "HCUK_BOOT_COIN") {
		t.Fatal("index boot does not inject the pool coin")
	}
	cosmos := readStaticBeta22(t, "cosmos.js")
	if !strings.Contains(cosmos, "HCUK_BOOT_COIN") {
		t.Fatal("cosmos default state is not seeded from the boot coin")
	}
}
