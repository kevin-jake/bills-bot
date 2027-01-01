package report_test

import (
	"testing"
	"time"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/report"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// points are months in a row from September 2026, in pesos. Nil is an unknown amount.
func points(pesos ...any) []report.Point {
	m := month(2026, time.September)
	out := make([]report.Point, len(pesos))
	for i, amount := range pesos {
		out[i].Month = m
		var p domain.Payable
		if amount != nil {
			p.AmountCents = cents(int64(amount.(int)) * 100)
		}
		out[i].Tally.Add(p)
		m = m.Next()
	}
	return out
}

func ticksOf(c *report.Chart) []string {
	var labels []string
	for _, tick := range c.Ticks {
		labels = append(labels, tick.Label)
	}
	return labels
}

func TestChartAxisIsRoundAndReachesTheLargestAmount(t *testing.T) {
	for most, want := range map[int][]string{
		0:         {"₱0"},
		1:         {"₱0", "₱1"},
		4:         {"₱0", "₱1", "₱2", "₱3", "₱4"},
		840:       {"₱0", "₱500", "₱1k"},
		1_001:     {"₱0", "₱500", "₱1k", "₱1.5k"},
		5_099:     {"₱0", "₱2k", "₱4k", "₱6k"},
		200_000:   {"₱0", "₱50k", "₱100k", "₱150k", "₱200k"},
		200_001:   {"₱0", "₱100k", "₱200k", "₱300k"},
		1_300_000: {"₱0", "₱500k", "₱1M", "₱1.5M"},
	} {
		chart := report.NewChart("Water", points(most))
		assert.Equal(t, want, ticksOf(chart), most)
		assert.Equal(t, float64(chart.Base), chart.Ticks[0].Y)
		if most > 0 {
			assert.Equal(t, float64(chart.Top), chart.Ticks[len(chart.Ticks)-1].Y)
		}
	}
}

func TestChartWithNothingToDraw(t *testing.T) {
	assert.Nil(t, report.NewChart("Water", nil))
	assert.Nil(t, report.NewChart("Water", points(nil, nil)))
}

func TestChartColumns(t *testing.T) {
	half := points(100, 50, 0, nil)
	half[1].Tally.Add(domain.Payable{})

	chart := report.NewChart("Water", half)

	assert.Equal(t, "Water by month, Sep 2026 to Dec 2026", chart.Label)
	assert.True(t, chart.NotFinal)
	assert.True(t, chart.Unknown)
	require.Len(t, chart.Columns, 4)
	full, part, zero, unknown := chart.Columns[0], chart.Columns[1], chart.Columns[2], chart.Columns[3]
	assert.Equal(t, "M64.8 142V14Q64.8 10 68.8 10H84.8Q88.8 10 88.8 14V142Z", full.Path, "as high as the plot")
	assert.Equal(t, "Sep 2026: ₱100.00", full.Title)
	assert.False(t, full.NotFinal)
	assert.Contains(t, part.Path, "Q134.3 76 ", "half as high")
	assert.Equal(t, "Oct 2026: ₱50.00 + 1 unknown", part.Title)
	assert.True(t, part.NotFinal)
	assert.Equal(t, report.Column{Title: "Nov 2026: ₱0.00", X: 215.8, Left: 181, Slot: 69.5, Mark: "0", Name: "Nov"}, zero)
	assert.Equal(t, "Dec 2026: no amount yet", unknown.Title)
	assert.Equal(t, "?", unknown.Mark)
	assert.Empty(t, unknown.Path, "an unknown amount is not drawn as zero")
}

func TestChartOfOneMonth(t *testing.T) {
	chart := report.NewChart("Water", points(100))

	assert.Equal(t, "Water in Sep 2026", chart.Label)
	assert.Equal(t, "M169 142V14Q169 10 173 10H189Q193 10 193 14V142Z", chart.Columns[0].Path, "no wider than any other")
}

func TestChartOfAllZeros(t *testing.T) {
	chart := report.NewChart("Water", points(0, 0))

	for _, column := range chart.Columns {
		assert.Equal(t, "0", column.Mark)
		assert.Empty(t, column.Path)
	}
}

func TestChartOfEqualAmountsDrawsEqualColumns(t *testing.T) {
	chart := report.NewChart("Water", points(300, 300))

	for _, column := range chart.Columns {
		assert.Contains(t, column.Path, " 10H", "both reach the ₱300 line at the top")
	}
}

func TestChartStillShowsASmallMonthBesideAHugeOne(t *testing.T) {
	chart := report.NewChart("Water", points(1, 1_000_000))

	assert.Contains(t, chart.Columns[0].Path, " 140H", "two units above the base line at 142")
}

func TestChartKeepsToTwelveMonthsAndNamesThoseThatFit(t *testing.T) {
	chart := report.NewChart("Water", points(9_000_000, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12))

	require.Len(t, chart.Columns, 12)
	assert.Equal(t, "₱15", ticksOf(chart)[3], "the thirteenth month back does not stretch the scale")
	var names []string
	for _, column := range chart.Columns {
		names = append(names, column.Name+column.Year)
	}
	assert.Equal(t, []string{"", "Nov2026", "", "Jan2027", "", "Mar", "", "May", "", "Jul", "", "Sep"}, names)
}

func TestSectionTotalsAddUpToTheMonth(t *testing.T) {
	snap := september()
	totals := report.SectionTotals(snap)

	assert.Equal(t, []report.SectionTotal{
		{Name: "BDO", Total: domain.Tally{Cents: 1234567, Unknown: 1, Count: 2}, Percent: 100},
		{Name: "Utilities", Total: domain.Tally{Cents: 84050, Count: 1}, Percent: 6.8,
			OnCards: domain.Tally{Cents: 509900, Count: 1}},
	}, totals)
	assert.Equal(t, snap.Billed().Cents, totals[0].Total.Cents+totals[1].Total.Cents)
	assert.Empty(t, report.SectionTotals(domain.Snapshot{}))
}

func TestSectionTotalsWithNoAmounts(t *testing.T) {
	snap := september()
	for i := range snap.Payables {
		snap.Payables[i].AmountCents = nil
	}
	for _, total := range report.SectionTotals(snap) {
		assert.Zero(t, total.Percent)
		assert.False(t, total.Total.Entered())
	}
}
