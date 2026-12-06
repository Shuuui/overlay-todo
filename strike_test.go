package main

import "testing"

func TestStrikeVisibleRecentThree(t *testing.T) {
	c := &Config{MaxStrikes: 3, Tasks: []Task{
		{Text: "a", Done: true, DoneAt: 100},
		{Text: "b", Done: true, DoneAt: 200},
		{Text: "c", Done: true, DoneAt: 300},
		{Text: "d", Done: true, DoneAt: 400},
		{Text: "e"},
	}}
	// 最近完成的 d/c/b 应有删除线，最早的 a 不应有。
	want := []bool{false, true, true, true, false}
	for i, w := range want {
		if got := c.strikeVisible(i); got != w {
			t.Errorf("strikeVisible(%d)=%v want %v", i, got, w)
		}
	}
	rs := c.recentStrikes()
	if len(rs) != 3 || rs[0] != 1 || rs[1] != 2 || rs[2] != 3 {
		t.Errorf("recentStrikes=%v want [1 2 3]", rs)
	}
}

func TestStrikeVisibleBackfill(t *testing.T) {
	// 回头补划：最后完成的是索引 0，应该由它取代索引 1 的删除线。
	c := &Config{MaxStrikes: 2, Tasks: []Task{
		{Text: "a", Done: true, DoneAt: 900},
		{Text: "b", Done: true, DoneAt: 100},
		{Text: "c", Done: true, DoneAt: 200},
		{Text: "d"},
	}}
	want := []bool{true, false, true, false}
	for i, w := range want {
		if got := c.strikeVisible(i); got != w {
			t.Errorf("strikeVisible(%d)=%v want %v", i, got, w)
		}
	}
}

func TestStrikeVisibleUnlimited(t *testing.T) {
	c := &Config{MaxStrikes: 0, Tasks: []Task{
		{Text: "a", Done: true, DoneAt: 1},
		{Text: "b", Done: true, DoneAt: 2},
	}}
	if !c.strikeVisible(0) || !c.strikeVisible(1) {
		t.Error("MaxStrikes=0 should show all")
	}
	if c.strikeVisible(5) {
		t.Error("out of range should be false")
	}
}

func TestStrikeVisibleLegacyNoDoneAt(t *testing.T) {
	// 老配置没有 doneAt：按行序取最后 N 条，与旧行为一致。
	c := &Config{MaxStrikes: 2, Tasks: []Task{
		{Text: "a", Done: true},
		{Text: "b", Done: true},
		{Text: "c", Done: true},
	}}
	want := []bool{false, true, true}
	for i, w := range want {
		if got := c.strikeVisible(i); got != w {
			t.Errorf("strikeVisible(%d)=%v want %v", i, got, w)
		}
	}
}
