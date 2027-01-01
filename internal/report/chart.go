package report

import (
	"fmt"
	"math"
	"strconv"

	"github.com/kevin-jake/bills-bot/internal/domain"
)

// The chart's measurements, in the units of its viewBox. It is about as wide as a phone shows
// it, so a unit is about a pixel there.
const (
	chartMonths = 12
	chartWidth  = 320
	chartLeft   = 42
	chartTop    = 10
	chartBase   = 142
	chartHeight = 174

	// widestColumn is how thick a column gets when there are few months.
	widestColumn = 24
	// mostLabels is how many month names fit side by side.
	mostLabels = 7
)

// Point is what one month came to.
type Point struct {
	Month domain.Month
	Tally domain.Tally
}

// Chart is a column chart of amounts by month, laid out and ready to draw.
type Chart struct {
	// Label says what the chart shows, for someone who cannot see it.
	Label string
	// Left, Top and Base are the edges of the plot, and Plot its height.
	Width, Height         int
	Left, Top, Base, Plot int
	Ticks                 []Tick
	Columns               []Column
	// NotFinal and Unknown say which of the two special cases is on the chart and needs
	// explaining.
	NotFinal, Unknown bool
}

// Tick is one line across the chart, and the amount it stands for.
type Tick struct {
	Label string
	Y     float64
}

// Column is one month on a Chart.
type Column struct {
	// Title is the month and its exact amount.
	Title string
	// X is the middle of the column. Left and Slot are the whole width the month has.
	X, Left, Slot float64
	// Path draws the column. It is empty when there is none to draw, and Mark then says why:
	// "?" for an unknown amount and "0" for nothing due.
	Path, Mark string
	// NotFinal says that part of the month is still unknown.
	NotFinal bool
	// Name and Year are written under the column, both empty when there is no room, and Year
	// also when it is that of the name before.
	Name, Year string
}

// NewChart lays out the last twelve of points, which are oldest first. It returns nil when
// none of them has an amount, since there is then nothing to draw.
func NewChart(what string, points []Point) *Chart {
	points = points[max(len(points)-chartMonths, 0):]
	var most int64
	entered := false
	for _, point := range points {
		most = max(most, point.Tally.Cents)
		entered = entered || point.Tally.Entered()
	}
	if !entered {
		return nil
	}

	first, last := points[0].Month, points[len(points)-1].Month
	chart := &Chart{
		Label: fmt.Sprintf("%s by month, %s to %s", what, first.Short(), last.Short()),
		Width: chartWidth, Height: chartHeight,
		Left: chartLeft, Top: chartTop, Base: chartBase,
		Plot: chartBase - chartTop,
	}
	if first == last {
		chart.Label = what + " in " + first.Short()
	}

	ticks := axisTicks(most)
	top := ticks[len(ticks)-1]
	height := func(cents int64) float64 {
		if top == 0 {
			return 0
		}
		return float64(chartBase-chartTop) * float64(cents) / float64(top)
	}
	for _, cents := range ticks {
		chart.Ticks = append(chart.Ticks, Tick{Label: compactPesos(cents), Y: tenths(chartBase - height(cents))})
	}

	slot := float64(chartWidth-chartLeft) / float64(len(points))
	every := (len(points) + mostLabels - 1) / mostLabels
	year := 0
	for i, point := range points {
		left := chartLeft + slot*float64(i)
		column := Column{
			Title:    point.Month.Short() + ": " + exactly(point.Tally),
			X:        tenths(left + slot/2),
			Left:     tenths(left),
			Slot:     tenths(slot),
			NotFinal: point.Tally.Entered() && point.Tally.Unknown > 0,
		}
		switch {
		case !point.Tally.Entered():
			column.Mark = "?"
			chart.Unknown = true
		case point.Tally.Cents == 0:
			column.Mark = "0"
		default:
			// Beside a far larger month a small one still has to show.
			column.Path = columnPath(left+slot/2, min(slot*.7, widestColumn), max(height(point.Tally.Cents), 2))
		}
		chart.NotFinal = chart.NotFinal || column.NotFinal
		// Counted from the newest month, so that it is always named.
		if (len(points)-1-i)%every == 0 {
			column.Name = point.Month.Month.String()[:3]
			if point.Month.Year != year {
				year = point.Month.Year
				column.Year = strconv.Itoa(year)
			}
		}
		chart.Columns = append(chart.Columns, column)
	}
	return chart
}

// columnPath draws a column standing on the base line, with its top corners rounded.
func columnPath(middle, width, height float64) string {
	left, right, top := tenths(middle-width/2), tenths(middle+width/2), tenths(chartBase-height)
	r := tenths(min(4, height, width/2))
	return fmt.Sprintf("M%g %dV%gQ%g %g %g %gH%gQ%g %g %g %gV%dZ", left, chartBase, tenths(top+r),
		left, top, tenths(left+r), top, tenths(right-r), right, top, right, tenths(top+r), chartBase)
}

// exactly writes a month's amount in full, with what is missing from it.
func exactly(t domain.Tally) string {
	switch {
	case !t.Entered():
		return "no amount yet"
	case t.Unknown > 0:
		return fmt.Sprintf("%s + %d unknown", domain.FormatPesos(t.Cents), t.Unknown)
	}
	return domain.FormatPesos(t.Cents)
}

// axisTicks picks up to five round amounts from zero to at least most: steps of 1, 2 or 5
// pesos, or of ten, a hundred and so on times that. When nothing was due, zero is the axis.
func axisTicks(most int64) []int64 {
	ticks := []int64{0}
	if most <= 0 {
		return ticks
	}
	step := int64(100)
	for i := 0; step < (most+3)/4; i++ {
		if i%3 == 1 {
			step = step / 2 * 5
		} else {
			step *= 2
		}
	}
	for ticks[len(ticks)-1] < most {
		ticks = append(ticks, ticks[len(ticks)-1]+step)
	}
	return ticks
}

// compactPesos writes a round amount as short as an axis needs it: ₱500, ₱1.5k, ₱50k, ₱2M.
func compactPesos(cents int64) string {
	pesos, unit := float64(cents)/100, ""
	switch {
	case pesos >= 1_000_000:
		pesos, unit = pesos/1_000_000, "M"
	case pesos >= 1_000:
		pesos, unit = pesos/1_000, "k"
	}
	return "₱" + strconv.FormatFloat(pesos, 'f', -1, 64) + unit
}

// tenths rounds to one decimal, which is finer than any screen draws.
func tenths(v float64) float64 { return math.Round(v*10) / 10 }
