package v1

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/clipperhouse/displaywidth"
	"github.com/klauspost/lctime"

	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
)

// slotTimes returns the preferred times of day (in minutes since midnight) for the 4 slots.
func slotTimes() []int {
	return []int{9 * 60, 12 * 60, 18 * 60, 22 * 60}
}

// printDay renders a single forecast day in the classic v1 box style.
func (r *V1Renderer) printDay(day weather, opts *options.Options, l10n localization.L10n) ([]string, error) {
	if opts == nil {
		opts = &options.Options{}
	}

	// Select best hourly slots for morning, noon, evening, night
	slots := r.selectBestHourlySlots(day.Hourly)

	// Handle right-to-left languages
	if r.rightToLeft {
		slots[0], slots[3] = slots[3], slots[0]
		slots[1], slots[2] = slots[2], slots[1]
	}

	// Format all 4 blocks first (each block = 5 lines)
	var blocks [4][]string
	for i, slot := range slots {
		// if opts.Narrow && (i == 1 || i == 2) {
		// 	continue // skip middle slots in narrow mode
		// }
		blocks[i] = r.formatCond("│", slot, false, opts)
	}

	// Build date header with localization
	dateName, err := r.formatDate(day.Date, opts, l10n)
	if err != nil {
		return nil, err
	}
	dateCell := justifyCenter(dateName, 12)
	dateW := displaywidth.String(dateCell)
	if dateW < 13 {
		dateW = 13
	}
	dateFmt := "┤" + dateCell + "├"
	dateFmtWidth := displaywidth.String(dateFmt)

	// Header decorations (the ┌…┐ box above the date and the └…┬…┘ box in
	// the names row) span from the ┤ column to the ├ column inclusive, so
	// their corners line up exactly with the date row's frame marks.
	// That is dateW+2 columns wide, starting one column left of the date
	// text. The names-row gaps are computed so the names row keeps its
	// designed total width (original middle segment: 6 + 15 + 6 = 27).
	const origMiddle = 6 + 15 + 6
	topBox := "┌" + strings.Repeat("─", dateW) + "┐"
	boxLeft := dateW / 2
	bottomBox := "└" + strings.Repeat("─", boxLeft) + "┬" + strings.Repeat("─", dateW-1-boxLeft) + "┘"
	const origBottomBox = "└──────┬──────┘"

	// Daytime translations (Morning, Noon, Evening, Night)
	trans := []string{
		l10n.Text("CAPTION_MORNING"),
		l10n.Text("CAPTION_NOON"),
		l10n.Text("CAPTION_EVENING"),
		l10n.Text("CAPTION_NIGHT"),
	}

	// Narrow mode layout
	if opts.Narrow {
		// The date row must span exactly the same width as the names row.
		// Fixed characters: "┌" + 23 dashes + dateFmt + 23 dashes + "┐". If the
		// localized date is wider than the names row allows, shrink the right
		// dash run so the total row width stays aligned instead of overflowing.
		// The bottom box starts at the date text column (25); the gaps absorb
		// both its shift and its width change so the names row width is kept.
		wm1 := displaywidth.String(justifyCenter(trans[1], 16))
		gapL := 24 - 1 - wm1
		gapR := origMiddle - gapL - (dateW + 2)
		if gapL < 0 {
			gapL = 0
		}
		if gapR < 0 {
			gapR = 0
		}
		names := "│" + strings.Repeat(" ", gapL) + justifyCenter(trans[1], 16) +
			bottomBox + justifyCenter(trans[3], 16) + strings.Repeat(" ", gapR) + "│"

		narrowRun := displaywidth.String(names) - 48 - dateFmtWidth
		if narrowRun < -23 {
			narrowRun = -23
		}

		var ret []string
		ret = append(ret, strings.Repeat(" ", 24)+topBox)
		ret = append(ret, "┌───────────────────────"+dateFmt+strings.Repeat("─", 23+narrowRun)+"┐")
		ret = append(ret, names)
		ret = append(ret, "├──────────────────────────────┼──────────────────────────────┤")

		// Merge lines from the two active blocks (Morning + Night)
		for lineIdx := 0; lineIdx < 5; lineIdx++ {
			left := blocks[1][lineIdx]
			right := blocks[3][lineIdx]
			ret = append(ret, left+right+"│")
		}

		ret = append(ret, "└──────────────────────────────┴──────────────────────────────┘")
		return ret, nil
	}

	// Wide mode layout
	var names, decoLine string
	if r.rightToLeft {
		// Keep the original RTL geometry (fixed 1-space gaps, 15-column box).
		decoLine = "                                                       ┌─────────────┐"
		names = "│" + justifyCenter(trans[3], 29) + "│ " + justifyCenter(trans[2], 21) +
			origBottomBox + justifyCenter(trans[1], 21) + " │" + justifyCenter(trans[0], 29) + "│"
	} else {
		// The bottom box starts at the date text column (56); the gaps absorb
		// both its shift and its width change, keeping the names row at its
		// designed total width.
		c0 := justifyCenter(trans[0], 29)
		wm1 := displaywidth.String(justifyCenter(trans[1], 16))
		gapL := 55 - 1 - displaywidth.String(c0) - 1 - wm1
		gapR := origMiddle - gapL - (dateW + 2)
		if gapL < 0 {
			gapL = 0
		}
		if gapR < 0 {
			gapR = 0
		}
		decoLine = strings.Repeat(" ", 55) + topBox
		names = "│" + c0 + "│" + strings.Repeat(" ", gapL) + justifyCenter(trans[1], 16) +
			bottomBox + justifyCenter(trans[2], 16) + strings.Repeat(" ", gapR) + "│" + justifyCenter(trans[3], 29) + "│"
	}

	// Same width-preservation as narrow mode. Fixed characters in the wide
	// date row: "┌" + 30 dashes + "┬" + 23 dashes + dateFmt + 23 dashes +
	// "┬" + 30 dashes + "┐" (= 110 non-date columns). Adjust the right dash
	// run by the difference so the date row matches the names row width and
	// keeps its "┬" separators aligned with the "│" below.
	wideRun := displaywidth.String(names) - 110 - dateFmtWidth
	if wideRun < -23 {
		wideRun = -23
	}

	var ret []string
	ret = append(ret, decoLine)
	ret = append(ret, "┌──────────────────────────────┬───────────────────────"+dateFmt+strings.Repeat("─", 23+wideRun)+"┬──────────────────────────────┐")
	ret = append(ret, names)
	ret = append(ret, "├──────────────────────────────┼──────────────────────────────┼──────────────────────────────┼──────────────────────────────┤")

	// Merge 4 blocks horizontally, line by line
	for lineIdx := 0; lineIdx < 5; lineIdx++ {
		line := blocks[0][lineIdx] + blocks[1][lineIdx] + blocks[2][lineIdx] + blocks[3][lineIdx] + "│"
		ret = append(ret, line)
	}

	ret = append(ret, "└──────────────────────────────┴──────────────────────────────┴──────────────────────────────┴──────────────────────────────┘")

	return ret, nil
}

// selectBestHourlySlots picks the best matching hourly entry for each target time slot.
func (r *V1Renderer) selectBestHourlySlots(hourly []cond) [4]cond {
	var slots [4]cond
	targets := slotTimes()

	for _, h := range hourly {
		minutes := parseTimeToMinutes(h.Time)

		for i, target := range targets {
			if math.Abs(float64(minutes-target)) < math.Abs(float64(h2m(slots[i])-target)) {
				slots[i] = h
			}
		}
	}
	return slots
}

// formatDate returns localized and optionally reversed date string for the header.
func (r *V1Renderer) formatDate(dateStr string, opts *options.Options, l10n localization.L10n) (string, error) {
	d, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return "", fmt.Errorf("invalid date %s: %w", dateStr, err)
	}

	localeStr := l10n.Text("LOCALE")
	if err := lctime.SetLocale(localeStr); err != nil {
		return "", err
	}

	var dateName string
	if r.rightToLeft {
		dow := lctime.Strftime("%a", d)
		day := lctime.Strftime("%d", d)
		month := lctime.Strftime("%b", d)
		dateName = reverse(month) + " " + day + " " + reverse(dow)
	} else {
		dateFormat := "%a %d %b"
		switch opts.Lang {
		case "ko":
			dateFormat = "%b %d일 %a"
		case "lv":
			dateFormat = "%a., %d. %b."
		case "zh", "zh-cn", "zh-tw":
			dateFormat = "%b%d日%A"
		}
		dateName = lctime.Strftime(dateFormat, d)
	}
	return dateName, nil
}
