package preview

import (
	"bytes"
	"context"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/Maderaojen/specula/internal/msg"
)

// tablePreviewer lines up CSV and TSV files as a table.
type tablePreviewer struct{}

func (tablePreviewer) Name() string { return msg.T("preview.table") }
func (tablePreviewer) Deps() []Dep  { return nil }
func (tablePreviewer) Match(f File) bool {
	return hasExt(f, ".csv", ".tsv") && LooksText(f.Head)
}

func (tablePreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	raw, cut, err := readHead(ctx, f.Path, lim.TextBytes)
	if err != nil {
		return Result{}, err
	}
	text, enc := Decode(raw)
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	if f.Ext == ".tsv" {
		r.Comma = '\t'
	}
	var rows [][]string
	most := lim.rows(5000)
	for len(rows) < most {
		rec, err := r.Read()
		if err != nil {
			break
		}
		for i := range rec {
			rec[i] = Clean(rec[i])
		}
		rows = append(rows, rec)
	}
	if len(rows) == 0 {
		// Not really a table: show it as text instead.
		return textPreviewer{}.Preview(ctx, f, lim)
	}
	wide := slices.ContainsFunc(rows, tooWide)
	res := Result{
		Kind:      KindText,
		Format:    msg.T("preview.table_format", enc),
		Lines:     RenderTable(rows, lim.Columns, true),
		Truncated: cut || len(rows) >= most,
		Info:      []string{fact("info.encoding", enc), fact("info.rows", strconv.Itoa(len(rows)))},
		Aligned:   true,
	}
	switch {
	case res.Truncated && wide:
		res.Note = msg.T("preview.table_cut_both", len(rows), maxColumns)
	case res.Truncated:
		res.Note = msg.T("preview.table_cut", len(rows))
	case wide:
		res.Truncated, res.Note = true, msg.T("preview.columns_cut", maxColumns)
	}
	return res, nil
}

// cells measures text with ambiguous-width characters as one cell, whatever
// the locale, as Lip Gloss does.
var cells = &runewidth.Condition{StrictEmojiNeutral: true}

// maxColumns is the most columns of a table that are shown. Every line is
// padded to the width of all of them, so one long row makes them all long.
const maxColumns = 200

func tooWide(row []string) bool { return len(row) > maxColumns }

// RenderTable lines up rows in columns no wider than maxCol cells, with a
// rule under the first row when header is set. Of a row with more than 200
// columns it shows those and "…".
func RenderTable(rows [][]string, maxCol int, header bool) []string {
	if slices.ContainsFunc(rows, tooWide) {
		rows = slices.Clone(rows)
		for i, row := range rows {
			if tooWide(row) {
				rows[i] = append(row[:maxColumns:maxColumns], "…")
			}
		}
	}
	var widths []int
	for _, row := range rows {
		for i, c := range row {
			w := cells.StringWidth(c)
			if w > maxCol {
				w = maxCol
			}
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			if w > widths[i] {
				widths[i] = w
			}
		}
	}
	out := make([]string, 0, len(rows)+1)
	for r, row := range rows {
		var b bytes.Buffer
		for i := range widths {
			c := ""
			if i < len(row) {
				c = strings.ReplaceAll(row[i], "\n", " ")
			}
			if cells.StringWidth(c) > widths[i] {
				c = cells.Truncate(c, widths[i], "…")
			}
			if i > 0 {
				b.WriteString(" │ ")
			}
			b.WriteString(c)
			if i < len(widths)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-cells.StringWidth(c)))
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
		if r == 0 && header && len(rows) > 1 {
			var rule []string
			for _, w := range widths {
				rule = append(rule, strings.Repeat("─", w))
			}
			out = append(out, strings.Join(rule, "─┼─"))
		}
	}
	return out
}
