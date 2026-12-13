package main

import "fmt"

// A trial returns 1 for the same crash, 2 for success, 0 for cancellation.
type crashTrial func([]string) (int, error)

// Minimize a known failing set using subset and complement trials. Result is
// 1-minimal under deterministic outcomes, not necessarily globally smallest.
func minimizeCrash(cur []string, test crashTrial) ([]string, bool, error) {
	cur = append([]string(nil), cur...)
	gran := 2
	for len(cur) > 1 {
		if gran > len(cur) {
			gran = len(cur)
		}
		reduced := false
		for pass := 0; pass < 2 && !reduced; pass++ {
			for i := 0; i < gran; i++ {
				lo, hi := i*len(cur)/gran, (i+1)*len(cur)/gran
				part := cur[lo:hi]
				if pass == 1 {
					if gran == 2 {
						break
					}
					part = complement(cur, part)
				}
				n, e := test(part)
				if e != nil || n == 0 {
					return nil, false, e
				}
				if n != 1 && n != 2 {
					return nil, false, fmt.Errorf("неизвестный результат теста")
				}
				if n == 1 {
					cur = part
					gran = 2
					reduced = true
					break
				}
			}
		}
		if !reduced {
			if gran == len(cur) {
				break
			}
			gran *= 2
		}
	}
	return cur, true, nil
}

// Discover one minimal failing set at a time, disable a user-selected member,
// then verify all remaining archives together. Never assumes independent faults.
func findRepair(all []string, test crashTrial, choose func([]string) (string, error)) ([]string, bool, error) {
	remaining := append([]string(nil), all...)
	var excluded []string
	for len(remaining) > 0 {
		group, ok, e := minimizeCrash(remaining, test)
		if e != nil || !ok {
			return nil, false, e
		}
		selected, e := choose(group)
		if e != nil || selected == "" {
			return nil, false, e
		}
		found := false
		for _, p := range group {
			if p == selected {
				found = true
				break
			}
		}
		if !found {
			return nil, false, fmt.Errorf("выбор вне группы")
		}
		excluded = append(excluded, selected)
		remaining = complement(remaining, []string{selected})
		n, e := test(remaining)
		if e != nil || n == 0 {
			return nil, false, e
		}
		if n == 2 {
			return excluded, true, nil
		}
		if n != 1 {
			return nil, false, fmt.Errorf("неизвестный результат теста")
		}
	}
	return nil, false, fmt.Errorf("ошибка сохраняется без проверяемых архивов; результат нестабилен")
}
