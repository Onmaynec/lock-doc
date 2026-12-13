package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repairFixture(t *testing.T, text string) (string, string, string) {
	t.Helper()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	g, d := setup(t)
	fixture(t, filepath.Join(d, "pak01_dir.vpk"), 2, "test", 0x7fff)
	fixture(t, filepath.Join(d, "pak02_dir.vpk"), 2, "other", 0x7fff)
	log := filepath.Join(citadel(g), "console.log")
	if e := os.WriteFile(log, []byte(text), 0600); e != nil {
		t.Fatal(e)
	}
	return g, d, log
}
func hasRule(p RepairPlan, cat string) bool {
	for _, r := range p.Rules {
		if r.Category == cat {
			return true
		}
	}
	return false
}
func repairInput(t *testing.T, s string) {
	t.Helper()
	old := stdin
	stdin = bufio.NewReader(strings.NewReader(s))
	t.Cleanup(func() { stdin = old })
}
func TestRepairCatalog(t *testing.T) {
	ids, cats := map[string]bool{}, map[string]bool{}
	for _, r := range repairRules {
		if ids[r.ID] || cats[r.Category] || len(r.Steps) == 0 {
			t.Fatal(r)
		}
		ids[r.ID] = true
		cats[r.Category] = true
	}
	if len(ids) != 14 {
		t.Fatal(ids)
	}
}
func TestRepairFreshFatal(t *testing.T) {
	g, d, _ := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	p := buildRepairPlan(g, "")
	if p.Log == nil || !hasRule(p, "panorama") || len(p.Candidates) != 1 || !p.Candidates[0].Testable || p.Candidates[0].Archive != filepath.Join("addons", "pak01_dir.vpk") {
		t.Fatalf("%+v", p)
	}
	if exists(backup(g)) || !regular(filepath.Join(d, "pak01_dir.vpk")) {
		t.Fatal("mutated game")
	}
}
func TestRepairOldLog(t *testing.T) {
	g, _, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	old := time.Now().Add(-48 * time.Hour)
	if e := os.Chtimes(log, old, old); e != nil {
		t.Fatal(e)
	}
	p := buildRepairPlan(g, log)
	if p.Log == nil || !p.Log.AgeWarning || len(p.Candidates) != 0 || !hasRule(p, "unknown") {
		t.Fatalf("%+v", p)
	}
}
func TestRepairOrdinaryError(t *testing.T) {
	g, _, log := repairFixture(t, "Error: Failed to load panorama/layout/test.xml\n")
	p := buildRepairPlan(g, log)
	if len(p.Candidates) != 0 || !hasRule(p, "panorama") {
		t.Fatalf("%+v", p)
	}
}
func TestRepairNoLog(t *testing.T) {
	g, _, log := repairFixture(t, "test")
	os.Remove(log)
	p := buildRepairPlan(g, "")
	if p.Log != nil || !hasRule(p, "unknown") || len(p.Candidates) != 0 {
		t.Fatalf("%+v", p)
	}
}
func TestRepairBroken(t *testing.T) {
	g, d, log := repairFixture(t, "test")
	os.WriteFile(filepath.Join(d, "pak03_dir.vpk"), []byte("bad"), 0600)
	p := buildRepairPlan(g, log)
	if !hasRule(p, "broken_vpk") || p.Broken != 1 || len(p.Candidates) != 1 || !p.Candidates[0].Testable {
		t.Fatalf("%+v", p)
	}
}
func TestRepairGapRefusal(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	os.Rename(filepath.Join(d, "pak02_dir.vpk"), filepath.Join(d, "pak09_dir.vpk"))
	p := buildRepairPlan(g, log)
	if !hasRule(p, "numbering") || len(p.Candidates) != 1 || p.Candidates[0].Testable {
		t.Fatalf("%+v", p)
	}
}
func TestRepairActiveSession(t *testing.T) {
	g, d, _ := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	j, e := plan(g, d, []string{filepath.Join(d, "pak01_dir.vpk")})
	if e != nil {
		t.Fatal(e)
	}
	if e = stage(g, j); e != nil {
		t.Fatal(e)
	}
	p := buildRepairPlan(g, "")
	if !p.ActiveRecovery || p.Log != nil || len(p.Candidates) != 0 || !hasRule(p, "recovery") {
		t.Fatalf("%+v", p)
	}
	if e = restore(g); e != nil {
		t.Fatal(e)
	}
}
func TestRepairUnsafePath(t *testing.T) {
	g, _, _ := repairFixture(t, "test")
	for _, p := range []string{"..", filepath.Join("..", "pak01_dir.vpk"), filepath.Join("addons", "missing_dir.vpk"), filepath.Join(g, "pak01_dir.vpk")} {
		if _, e := candidatePlan(g, p, false); e == nil {
			t.Fatal(p)
		}
	}
}
func TestRepairNonstandard(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	os.Rename(filepath.Join(d, "pak01_dir.vpk"), filepath.Join(d, "custom.vpk"))
	p := buildRepairPlan(g, log)
	if len(p.Candidates) != 1 || p.Candidates[0].Testable {
		t.Fatalf("%+v", p)
	}
}
func TestRepairPreviewOnly(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	out := filepath.Join(t.TempDir(), "repair.json")
	if e := quickRepair(g, log, out, false); e != nil {
		t.Fatal(e)
	}
	if !regular(out) || exists(backup(g)) || !regular(filepath.Join(d, "pak01_dir.vpk")) {
		t.Fatal("unexpected files")
	}
	if e := quickRepair(g, log, out, false); e == nil {
		t.Fatal("overwrote report")
	}
}
func TestRepairCancel(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	repairInput(t, "1\nн\n")
	if e := quickRepair(g, log, "", true); e != nil {
		t.Fatal(e)
	}
	if exists(backup(g)) || !regular(filepath.Join(d, "pak02_dir.vpk")) {
		t.Fatal("changed on cancellation")
	}
}
func TestRepairFailedTrialRestores(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	repairInput(t, "1\nда\nн\n1\n")
	if e := quickRepair(g, log, "", true); e != nil {
		t.Fatal(e)
	}
	if exists(backup(g)) || !regular(filepath.Join(d, "pak02_dir.vpk")) {
		t.Fatal("not restored")
	}
	entries, e := readVPK(filepath.Join(d, "pak01_dir.vpk"))
	if e != nil || entries[0].Path != "panorama/layout/test.vxml_c" {
		t.Fatal(entries, e)
	}
}
func TestRepairSuccessfulTrialKeeps(t *testing.T) {
	g, d, log := repairFixture(t, "Fatal error: Failed to load panorama/layout/test.xml\n")
	repairInput(t, "1\nда\nн\n2\nда\n")
	if e := quickRepair(g, log, "", true); e != nil {
		t.Fatal(e)
	}
	if !exists(backup(g)) || exists(filepath.Join(d, "pak02_dir.vpk")) {
		t.Fatal("did not retain")
	}
	if e := restore(g); e != nil {
		t.Fatal(e)
	}
	if !regular(filepath.Join(d, "pak02_dir.vpk")) {
		t.Fatal("not restored")
	}
}
