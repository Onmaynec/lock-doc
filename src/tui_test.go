package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestMenuCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range menuSections {
		if s.Title == "" || len(s.Actions) == 0 || len(s.Actions) > 5 {
			t.Fatal(s)
		}
		for _, a := range s.Actions {
			if seen[a.ID] || a.Title == "" || a.Hint == "" {
				t.Fatal(a)
			}
			seen[a.ID] = true
		}
	}
	for i := 0; i <= 16; i++ {
		if _,ok := menuActionByID(strconv.Itoa(i)); !ok {
			t.Fatal("missing action",i)
		}
	}
	if len(seen) != 17 {
		t.Fatal(seen)
	}
}
func TestMenuNavigation(t *testing.T) {
	c := menuCursor{}
	if c.action().ID != "12" || c.move(keyUp).action().ID != "16" ||
		c.move(keyDown).action().ID != "1" || c.move(keyRight).action().ID != "2" ||
		c.move(keyLeft).move(keyEnd).action().ID != "0" {
		t.Fatal(c)
	}
	if c.move(keyEnd).move(keyRight).Row != 0 {
		t.Fatal("section must reset row")
	}
	if c.move(keyHome) != c || (menuCursor{-1,100}).action().ID != "12" {
		t.Fatal("invalid cursor")
	}
}
func TestDashboardSafetyAndWidth(t *testing.T) {
	old := colorful
	colorful = false
	defer func(){ colorful=old }()
	s := renderDashboard(strings.Repeat("long",40)+"\x1b[31m",true,menuCursor{},60)
	if strings.Contains(s,"\x1b") || !strings.Contains(s,"Сессия восстановления активна") ||
		!strings.Contains(s,"F2") || !strings.Contains(s,"Быстрый ремонт") {
		t.Fatal(s)
	}
	for _,line := range strings.Split(s,"\n") {
		if len([]rune(line)) > 60 {
			t.Fatal(line)
		}
	}
}
func TestMenuFit(t *testing.T) {
	if fitMenuLine("абвг",3)!="аб…" || fitMenuLine("abc",1)!="…" || fitMenuLine("abc",0)!="" {
		t.Fatal("bad truncation")
	}
}
