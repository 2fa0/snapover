package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/2fa0/snapover/internal/clip"
	"github.com/2fa0/snapover/internal/history"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestBuildHistoryRowsGroupsPinnedAndDates(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.Local)
	entries := []history.Entry{
		{ID: "p1", Pinned: true, At: now.Add(-48 * time.Hour)},
		{ID: "t1", At: now.Add(-10 * time.Minute)},
		{ID: "t2", At: now.Add(-2 * time.Hour)},
		{ID: "y1", At: now.AddDate(0, 0, -1)},
		{ID: "o1", At: now.AddDate(0, 0, -3)},
	}
	rows := buildHistoryRows(entries, true, now)
	want := []historyListRow{
		{header: "置顶", entryIdx: -1},
		{entryIdx: 0},
		{header: "今天", entryIdx: -1},
		{entryIdx: 1},
		{entryIdx: 2},
		{header: "昨天", entryIdx: -1},
		{entryIdx: 3},
		{header: "更早", entryIdx: -1},
		{entryIdx: 4},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows (%+v), want %d (%+v)", len(rows), rows, len(want), want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("row[%d] = %+v, want %+v", i, rows[i], want[i])
		}
	}

	pinnedOnly := buildHistoryRows(entries[:1], false, now)
	if len(pinnedOnly) != 1 || pinnedOnly[0].entryIdx != 0 {
		t.Fatalf("pinned filter should omit redundant header, got %+v", pinnedOnly)
	}
}

func TestHistorySelectionBridgeSkipsHeaders(t *testing.T) {
	a := &app{histSel: -1, histListRawSel: -1, histLastSel: -1}
	rows := []historyListRow{
		{header: "置顶", entryIdx: -1},
		{entryIdx: 0},
		{header: "今天", entryIdx: -1},
		{entryIdx: 1},
	}
	// External selection of entry 1 maps to raw row 3.
	a.histSel = 1
	a.syncHistoryListSelection(rows)
	if a.histListRawSel != 3 {
		t.Fatalf("histListRawSel = %d, want 3", a.histListRawSel)
	}
	// Clicking/moving list to raw row 1 maps back to entry 0.
	a.histListRawSel = 1
	a.applyHistoryRawSelection(rows)
	if a.histSel != 0 || a.histLastSel != 0 {
		t.Fatalf("histSel=%d histLastSel=%d, want 0", a.histSel, a.histLastSel)
	}
	// If raw index ever lands on a header, sync restores the entry row.
	a.histListRawSel = 2
	a.syncHistoryListSelection(rows)
	if a.histListRawSel != 1 || a.histSel != 0 {
		t.Fatalf("header landed with raw=%d sel=%d, want raw=1 sel=0", a.histListRawSel, a.histSel)
	}
	// Switching from "全部" (with sticky "置顶" header) to "置顶" (no header)
	// keeps histSel == 0 == histLastSel; raw index must remap from 1 to 0.
	pinnedRows := []historyListRow{{entryIdx: 0}, {entryIdx: 1}}
	a.syncHistoryListSelection(pinnedRows)
	if a.histListRawSel != 0 || a.histSel != 0 {
		t.Fatalf("after header removal raw=%d sel=%d, want raw=0 sel=0", a.histListRawSel, a.histSel)
	}
}

func TestHistoryShortcutsRespectInspectorTextFocus(t *testing.T) {
	a := interfaceTestApp(t)
	board := &pasteTestBoard{}
	a.board = board
	item, _ := clip.FromText("inspector selectable text")
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshEntries()
	a.setPage(pageHistory)
	a.inspector = inspectorPreview{
		id:   entry.ID,
		text: newPickTextPreview("inspector selectable text"),
	}

	tt := ui.NewTester(a.view, 960, 640)
	tt.Frame()
	if err := tt.Click("文本预览"); err != nil {
		t.Fatalf("could not focus inspector text preview editor: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if a.historyPaste != nil || a.pasteWorker != nil {
		t.Fatal("Cmd+C hijacked focused inspector text preview to copy whole entry")
	}
}

func TestHistoryDualColumnLayoutShowsInspectorAndGroups(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageHistory
	item, _ := clip.FromText("hello inspector")
	if _, err := a.hist.Add(history.DirLocal, "", item); err != nil {
		t.Fatal(err)
	}
	a.refreshEntries()
	a.histSel = 0

	wide := ui.NewTester(a.view, 960, 640)
	wide.Frame()
	if !wide.HasText("今天") {
		t.Fatal("missing today section header in grouped history list")
	}
	copyRect, ok := wide.Find("复制")
	if !ok {
		t.Fatal("missing copy button in inspector footer")
	}
	// Inspector sits on the right side of the 960px window.
	if copyRect.X < 600 {
		t.Fatalf("expected copy button inside right inspector pane, got rect=%+v", copyRect)
	}

	narrow := ui.NewTester(a.view, 720, 640)
	narrow.Frame()
	copyRect, ok = narrow.Find("复制")
	if !ok {
		t.Fatal("missing copy button in narrow single-column fallback")
	}
	if copyRect.X > 360 {
		t.Fatalf("expected copy button on bottom bar in narrow window, got rect=%+v", copyRect)
	}
}

func TestParseHistoryColorAndURLHost(t *testing.T) {
	for _, valid := range []string{"#fff", "#2F63E0", "  #2f63e080  "} {
		if _, ok := parseHistoryColor(valid); !ok {
			t.Fatalf("expected %q to parse as color", valid)
		}
	}
	for _, invalid := range []string{"", "#12", "#1234", "#xyz", "2f63e0", "#2f63e0 text"} {
		if _, ok := parseHistoryColor(invalid); ok {
			t.Fatalf("expected %q not to parse as color", invalid)
		}
	}
	for raw, want := range map[string]string{
		"https://example.com/path?q=1": "example.com",
		"http://localhost:8080/api":    "localhost",
	} {
		got, ok := parseHistoryURLHost(raw)
		if !ok || got != want {
			t.Fatalf("parseHistoryURLHost(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
	for _, invalid := range []string{"", "example.com", "https://example.com extra", "https://example.com\nsecond", "ftp://example.com"} {
		if _, ok := parseHistoryURLHost(invalid); ok {
			t.Fatalf("expected %q not to parse as http(s) URL", invalid)
		}
	}
}

func TestHistoryShortcutsAndUtilityCopy(t *testing.T) {
	a := interfaceTestApp(t)
	board := &pasteTestBoard{}
	a.board = board
	item, _ := clip.FromText("shortcut item")
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshEntries()
	a.setPage(pageHistory)
	if a.histSel != 0 {
		t.Fatalf("entering history should auto-select first entry, got %d", a.histSel)
	}

	tt := ui.NewTester(a.view, 960, 640)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	if !tt.Focused("搜索复制历史") {
		t.Fatal("Cmd+F did not focus history search field")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	waitHistoryCleanup(t, a)
	if updated, ok := a.hist.Find(entry.ID); !ok || !updated.Pinned {
		t.Fatalf("Cmd+Shift+P did not pin selected entry: ok=%v entry=%+v", ok, updated)
	}

	a.copyUtilityText("addr:1", "192.168.1.20:47821")
	if a.copiedKey != "addr:1" || len(board.writes) != 1 || board.writes[0].Text != "192.168.1.20:47821" {
		t.Fatalf("copyUtilityText wrote %+v (key=%q)", board.writes, a.copiedKey)
	}

	pt := ui.NewTester(a.pickerView, 340, 420)
	pt.Frame()
	if !pt.HasText("粘贴") || !pt.HasText("置顶") || !pt.HasText("删除") {
		t.Fatal("picker shortcut footer hints missing")
	}
}

func TestInspectorTextQuickToolFollowsTruncation(t *testing.T) {
	a := interfaceTestApp(t)
	a.page = pageHistory
	item, _ := clip.FromText("short body")
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshEntries()
	a.histSel = 0

	render := func() *ui.Tester {
		tt := ui.NewTester(a.view, 960, 640)
		tt.Frame()
		return tt
	}

	a.inspector = inspectorPreview{id: entry.ID, loading: true}
	loading := render()
	if _, ok := loading.Find("查看全文"); ok {
		t.Fatal("full text pill should not appear while preview is loading")
	}
	if _, ok := loading.Find("放大查看"); ok {
		t.Fatal("expand icon should not appear while preview is loading")
	}

	a.inspector = inspectorPreview{id: entry.ID, text: newPickTextPreview("short body"), more: false}
	complete := render()
	if complete.HasText("查看全文") {
		t.Fatal("untruncated text should not show the 查看全文 pill")
	}
	if _, ok := complete.Find("放大查看"); !ok {
		t.Fatal("untruncated text should show the 放大查看 icon button")
	}

	a.inspector = inspectorPreview{id: entry.ID, text: newPickTextPreview("truncated"), more: true}
	truncated := render()
	if !truncated.HasText("查看全文") {
		t.Fatal("truncated text should show the 查看全文 pill")
	}
}

func TestHistoryInspectorFullTextOpensWithoutHover(t *testing.T) {
	if os.Getenv("SNAPOVER_TEST_UI") != "1" {
		t.Skip("requires a desktop session; set SNAPOVER_TEST_UI=1")
	}
	a := interfaceTestApp(t)
	body := "开头\n" + strings.Repeat("全文内容\n", 4000) + "末尾"
	item, _ := clip.FromText(body)
	entry, err := a.hist.Add(history.DirLocal, "", item)
	if err != nil {
		t.Fatal(err)
	}
	var parent *mygo.Window
	mygo.RunOnMain(func() {
		a.refreshEntries()
		a.page = pageHistory
		a.histSel = 0
		a.openMainWindow()
		parent = a.win
		parent.Hide()
	})
	t.Cleanup(func() {
		mygo.RunOnMain(func() {
			a.closePickPreview()
			if a.pickOriginal != nil {
				a.pickOriginal.Close()
			}
			if a.win != nil {
				a.win.Close()
			}
			a.releaseThumbnails()
		})
	})

	mygo.RunOnMain(func() {
		// Hover-scoped loader still ignores requests without a matching hover preview.
		a.loadPickText(entry.ID, parent)
		if a.pickLoading {
			t.Error("loadPickText should still require matching hover state")
		}
		a.loadHistoryText(entry.ID)
	})
	waitForImageOpen(t, a)
	mygo.RunOnMain(func() {
		if a.pickOriginal == nil {
			t.Error("loadHistoryText did not open full text viewer without hover")
		}
	})
}
