package v1

import (
	"fmt"
	"math"
	"time"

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
	dateFmt := "┤" + justifyCenter(dateName, 12) + "├"

	// Daytime translations (Morning, Noon, Evening, Night)
	trans := []string{
		l10n.Text("CAPTION_MORNING"),
		l10n.Text("CAPTION_NOON"),
		l10n.Text("CAPTION_EVENING"),
		l10n.Text("CAPTION_NIGHT"),
	}

	// Narrow mode layout
	if opts.Narrow {
		// Noon and night, noon first in the reading order. The slots of a
		// right-to-left language are reversed above: night is 0, noon is 2.
		leftName, rightName, left, right := trans[1], trans[3], blocks[1], blocks[3]
		if r.rightToLeft {
			leftName, rightName, left, right = trans[3], trans[1], blocks[0], blocks[2]
		}
		names := "│      " + justifyCenter(leftName, 16) +
			"└──────┬──────┘" + justifyCenter(rightName, 16) + "      │"

		var ret []string
		ret = append(ret, "                        ┌─────────────┐")
		ret = append(ret, "┌───────────────────────"+dateFmt+"───────────────────────┐")
		ret = append(ret, names)
		ret = append(ret, "├──────────────────────────────┼──────────────────────────────┤")

		// Merge lines from the two active blocks (Noon + Night)
		for lineIdx := 0; lineIdx < 5; lineIdx++ {
			ret = append(ret, left[lineIdx]+right[lineIdx]+"│")
		}

		ret = append(ret, "└──────────────────────────────┴──────────────────────────────┘")
		return ret, nil
	}

	// Wide mode layout
	var names string
	if r.rightToLeft {
		names = "│" + justifyCenter(trans[3], 29) + "│ " + justifyCenter(trans[2], 21) +
			"└──────┬──────┘" + justifyCenter(trans[1], 21) + " │" + justifyCenter(trans[0], 29) + "│"
	} else {
		names = "│" + justifyCenter(trans[0], 29) + "│      " + justifyCenter(trans[1], 16) +
			"└──────┬──────┘" + justifyCenter(trans[2], 16) + "      │" + justifyCenter(trans[3], 29) + "│"
	}

	var ret []string
	ret = append(ret, "                                                       ┌─────────────┐")
	ret = append(ret, "┌──────────────────────────────┬───────────────────────"+dateFmt+"───────────────────────┬──────────────────────────────┐")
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
	localizer, err := lctime.NewLocalizer(localeStr)
	if err != nil {
		return "", err
	}

	var dateName string
	if r.rightToLeft {
		dow := localizer.Strftime("%a", d)
		day := localizer.Strftime("%d", d)
		month := localizer.Strftime("%b", d)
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
		dateName = localizer.Strftime(dateFormat, d)
	}
	return dateName, nil
}
