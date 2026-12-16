// Package v4 implements the "v4" polaroid view: every forecast moment is a
// pixel-art photo of its sky in a cream frame, with the readings below it.
//
// The scene is 32 x 24 pixels: a sky gradient for night, morning, day and
// evening, the sun or the moon in its phase with stars, up to four clouds,
// drizzle, rain, heavy rain, sleet or snow, haze, wind streaks and the ground.
// In a terminal one upper-half block shows two pixel rows.
package v4

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rivo/uniseg"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/clipperhouse/displaywidth"
	"github.com/klauspost/lctime"

	"github.com/chubin/wttr.in/internal/domain"
	"github.com/chubin/wttr.in/internal/localization"
	"github.com/chubin/wttr.in/internal/options"
	v1 "github.com/chubin/wttr.in/internal/renderer/v1"
)

const (
	cardWidth   = sceneWidth + 4 // two frame columns on either side
	cardGap     = 2
	cardsPerRow = 2
	reportWidth = cardsPerRow*cardWidth + (cardsPerRow-1)*cardGap
)

// hourlyView is the variant of the view with a photo for every hourly entry,
// which the weather data has for every third hour.
const hourlyView = "v4h"

var ansiEscape = regexp.MustCompile("\033\\[[0-9;]*m")

var (
	errNoWeather    = errors.New("no weather data provided")
	errEmptyWeather = errors.New("no weather data available")
)

// Renderer renders the polaroid view.
type Renderer struct{}

// NewV4Renderer creates a renderer for the v4 polaroid view.
func NewV4Renderer() *Renderer {
	return &Renderer{}
}

type card struct {
	scene   picture
	caption string
	lines   []string
}

// Render implements the weather.Renderer interface.
func (r *Renderer) Render(query domain.Query, localizer localization.Localizer) (domain.RenderOutput, error) {
	if query.Weather == nil || len(*query.Weather) == 0 {
		return domain.RenderOutput{}, errNoWeather
	}

	var data domain.Weather
	if err := json.Unmarshal(*query.Weather, &data); err != nil {
		return domain.RenderOutput{}, fmt.Errorf("failed to unmarshal weather data: %w", err)
	}
	if len(data.CurrentCondition) == 0 {
		return domain.RenderOutput{}, errEmptyWeather
	}

	opts := query.Options
	if opts == nil {
		opts = &options.Options{}
	}
	l10n := localization.New(localizer, opts)
	rightToLeft := opts.Lang == "he" || opts.Lang == "ar" || opts.Lang == "fa"
	p := painter{
		opts:        opts,
		l10n:        l10n,
		rightToLeft: rightToLeft,
		visual:      rightToLeft && opts.Output != "html",
	}

	var sb strings.Builder

	name := locationName(query, data, opts)
	if !opts.Superquiet && !opts.NoCity {
		if opts.Quiet || opts.NoCaption {
			sb.WriteString(p.align(name, reportWidth) + "\n\n")
		} else {
			sb.WriteString(p.align(p.join(p.text("CAPTION_WEATHER_REPORT_FOR"), name), reportWidth) + "\n\n")
		}
	}

	caption := l10n.Text("NOW")
	minutes, known := localClock(data.CurrentCondition[0], query.Location, time.Now())
	if known {
		caption = p.join(caption, clock(minutes))
	}
	latitude := 0.0
	if query.Location != nil {
		latitude = query.Location.Latitude
	}
	var today domain.WeatherDay
	if len(data.Weather) > 0 {
		today = data.Weather[0]
	}
	m, rd := currentCard(data.CurrentCondition[0], today, latitude, minutes)
	now := card{scene: paint(m), caption: caption, lines: p.readings(rd)}
	p.writeCards(&sb, []card{now})

	for i, day := range data.Weather {
		if i >= numDays(opts) {
			break
		}
		cards := p.dayCards(day, latitude)
		if len(cards) == 0 {
			continue
		}
		sb.WriteString("\n" + p.align("  "+p.bold(p.dateLabel(day.Date))+"  ", reportWidth) + "\n\n")
		p.writeCards(&sb, cards)
	}

	if !opts.CurrentOnly && !opts.Quiet && !opts.Superquiet && !opts.NoCity && query.Location != nil {
		fmt.Fprintf(&sb, "\n%s: %s [%v,%v]\n",
			l10n.Text("LOCATION"), query.Location.FullAddress, query.Location.Latitude, query.Location.Longitude)
	}

	return domain.RenderOutput{Content: []byte(sb.String()), Truecolor: true}, nil
}

// dayCards are the photos of one day: morning, noon, evening and night, only
// noon and night in a narrow report, or every hourly entry in the v4h view.
func (p painter) dayCards(day domain.WeatherDay, latitude float64) []card {
	cards := make([]card, 0, len(day.Hourly))
	add := func(h domain.Hourly, caption string) {
		m, r := hourlyCard(h, day, latitude)
		cards = append(cards, card{scene: paint(m), caption: caption, lines: p.readings(r)})
	}
	if p.opts.View == hourlyView && !p.opts.Narrow {
		for _, h := range day.Hourly {
			add(h, clock(hourlyMinutes(h.Time)))
		}

		return cards
	}
	captions := [4]string{"CAPTION_MORNING", "CAPTION_NOON", "CAPTION_EVENING", "CAPTION_NIGHT"}
	for i, h := range daySlots(day.Hourly, p.opts.Narrow) {
		if h == nil {
			continue
		}
		add(*h, p.join(p.text(captions[i]), clock(hourlyMinutes(h.Time))))
	}

	return cards
}

func locationName(query domain.Query, data domain.Weather, opts *options.Options) string {
	switch {
	case opts.Location != "":
		return opts.Location
	case query.Location != nil && query.Location.Name != "":
		return query.Location.Name
	case len(data.Request) > 0:
		return data.Request[0].Query
	default:
		return ""
	}
}

// numDays follows the forecast depth of the v1 view: 0, 1, 2 or 3 days.
func numDays(opts *options.Options) int {
	switch {
	case opts.Days > 0:
		return opts.Days
	case opts.CurrentOnly:
		return 0
	case opts.CurrentPlusToday:
		return 1
	case opts.CurrentPlusTwoDays:
		return 2
	default:
		return 3
	}
}

// painter writes cards with the options of one request.
type painter struct {
	opts *options.Options
	l10n localization.L10n
	// rightToLeft languages have their columns and lines from the right.
	rightToLeft bool
	// visual is set when a right-to-left text is written in the order it is
	// shown, for a terminal; a browser reorders it itself.
	visual bool
}

// visualTexts are the translations kept in the visual order of a terminal.
var visualTexts = map[string][]string{
	"he": {"CAPTION_WEATHER_REPORT_FOR", "CAPTION_MORNING", "CAPTION_NOON", "CAPTION_EVENING", "CAPTION_NIGHT"},
	"fa": {"CAPTION_MORNING", "CAPTION_NOON", "CAPTION_EVENING", "CAPTION_NIGHT"},
}

// text is a translation in the order of the output: a browser orders a
// right-to-left text itself, so it gets the reading order.
func (p painter) text(key string) string {
	s := p.l10n.Text(key)
	if !p.visual && slices.Contains(visualTexts[p.opts.Lang], key) {
		s = reverseGraphemes(s)
	}

	return s
}

// reverseGraphemes reverses a text by letters, keeping their marks.
func reverseGraphemes(s string) string {
	var letters []string
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		letters = append(letters, g.Str())
	}
	slices.Reverse(letters)

	return strings.Join(letters, "")
}

// clock formats minutes since midnight as 15:04.
func clock(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

// join puts two words in the reading order.
func (p painter) join(first, second string) string {
	if p.visual {
		return second + " " + first
	}

	return first + " " + second
}

// align moves a line to the right edge of n columns when the language is
// written from right to left.
func (p painter) align(s string, n int) string {
	if p.rightToLeft {
		s = strings.Repeat(" ", max(n-width(s), 0)) + s
	}

	return strings.TrimRight(s, " ")
}

func (p painter) color() bool {
	return !p.opts.NoTerminal
}

func (p painter) bold(s string) string {
	if !p.color() {
		return s
	}

	return "\033[1m" + s + "\033[0m"
}

// frame paints text in dark ink on the cream frame, or the other way round
// with inverted colours, for terminals with a light background.
func (p painter) frame(s string) string {
	const cream, ink = 0xf3efe4, 0x463e36

	switch {
	case !p.color():
		return s
	case p.opts.InvertedColors:
		return bg(ink) + fg(cream) + s + "\033[0m"
	default:
		return bg(cream) + fg(ink) + s + "\033[0m"
	}
}

func (p painter) dateLabel(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	if p.visual {
		return p.reversedDate(d)
	}
	format := "%a %d %b"
	switch p.opts.Lang {
	case "ko":
		format = "%b %d일 %a"
	case "lv":
		format = "%a., %d. %b."
	case "zh", "zh-cn", "zh-tw":
		format = "%b%d日%A"
	}
	if s, err := lctime.StrftimeLoc(p.l10n.Text("LOCALE"), format, d); err == nil {
		return s
	}

	return d.Format("Mon 02 Jan")
}

// reversedDate writes a date from right to left, as the v1 view does.
func (p painter) reversedDate(d time.Time) string {
	parts := make([]string, 0, 3)
	for _, format := range []string{"%b", "%d", "%a"} {
		part, err := lctime.StrftimeLoc(p.l10n.Text("LOCALE"), format, d)
		if err != nil {
			return d.Format("Jan 02 Mon")
		}
		if format != "%d" {
			runes := []rune(part)
			slices.Reverse(runes)
			part = string(runes)
		}
		parts = append(parts, part)
	}

	return strings.Join(parts, " ")
}

// sceneRows turns a picture into 12 terminal lines of 32 columns.
func (p painter) sceneRows(pic picture) []string {
	rows := make([]string, 0, sceneHeight/2)
	for y := 0; y < sceneHeight; y += 2 {
		var row strings.Builder
		row.WriteString(p.frame("  "))
		for x := range sceneWidth {
			if !p.color() {
				row.WriteString(monoGlyph(pic.ink[y][x], pic.ink[y+1][x], p.opts.Dumb))
				continue
			}
			// A colour stays set until the next escape, so only changes are written.
			top, bottom := pic.pixels[y][x], pic.pixels[y+1][x]
			if x == 0 || top != pic.pixels[y][x-1] {
				row.WriteString(fg(top))
			}
			if x == 0 || bottom != pic.pixels[y+1][x-1] {
				row.WriteString(bg(bottom))
			}
			row.WriteString("▀")
		}
		if p.color() {
			row.WriteString("\033[0m")
		}
		row.WriteString(p.frame("  "))
		rows = append(rows, row.String())
	}

	return rows
}

// fg and bg are 24-bit colour escapes.
func fg(rgb uint32) string {
	return fmt.Sprintf("\033[38;2;%d;%d;%dm", rgb>>16&255, rgb>>8&255, rgb&255)
}

func bg(rgb uint32) string {
	return fmt.Sprintf("\033[48;2;%d;%d;%dm", rgb>>16&255, rgb>>8&255, rgb&255)
}

// monoGlyph draws the silhouette of two pixel rows without colour.
func monoGlyph(top, bottom, ascii bool) string {
	switch {
	case top && bottom && ascii:
		return "#"
	case top && bottom:
		return "█"
	case top && ascii:
		return "^"
	case top:
		return "▀"
	case bottom && ascii:
		return "_"
	case bottom:
		return "▄"
	default:
		return " "
	}
}

// block lays out one card: the framed photo with its caption, an empty line
// and the readings, indented to where the picture starts.
func (p painter) block(c card) []string {
	blank := p.frame(strings.Repeat(" ", cardWidth))
	rows := []string{blank}
	rows = append(rows, p.sceneRows(c.scene)...)
	caption := p.align(truncate(c.caption, sceneWidth), sceneWidth)
	rows = append(rows, blank, p.frame(pad("  "+caption, cardWidth)), blank, "")
	for _, line := range c.lines {
		rows = append(rows, "  "+p.align(line, sceneWidth))
	}

	return rows
}

// writeCards puts cards side by side, two in a row and two plain columns
// apart, so that a report fits into a terminal of 80 columns.
func (p painter) writeCards(sb *strings.Builder, cards []card) {
	for start := 0; start < len(cards); start += cardsPerRow {
		end := min(start+cardsPerRow, len(cards))
		if start > 0 {
			sb.WriteString("\n")
		}
		blocks := make([][]string, 0, cardsPerRow)
		height := 0
		for _, c := range cards[start:end] {
			b := p.block(c)
			blocks = append(blocks, b)
			height = max(height, len(b))
		}
		if p.rightToLeft {
			slices.Reverse(blocks)
		}
		for row := range height {
			var line strings.Builder
			for i, b := range blocks {
				cell := ""
				if row < len(b) {
					cell = b[row]
				}
				if i > 0 {
					line.WriteString(strings.Repeat(" ", cardGap))
				}
				line.WriteString(pad(cell, cardWidth))
			}
			sb.WriteString(p.align(line.String(), reportWidth) + "\n")
		}
	}
}

// readings are the lines under a photo: the sky, temperature with the
// feels-like value, wind and precipitation.
func (p painter) readings(r reading) []string {
	return []string{
		truncate(r.desc, sceneWidth),
		p.temperature(r),
		p.wind(r),
		p.precipitation(r),
	}
}

func (p painter) imperial() bool {
	return p.opts.UseImperial || p.opts.UseUscs
}

// missing stands for a value the weather data lacks.
const missing = "—"

func (p painter) temperature(r reading) string {
	t, f, unit := r.tempC, r.feelsC, "°C"
	if p.imperial() {
		t, f, unit = r.tempF, r.feelsF, "°F"
	}
	if !t.known {
		return missing + " " + unit
	}
	// The colour follows the Celsius value whatever the unit.
	text := p.paint(p.tempColor(r.tempC.int()), strconv.Itoa(t.int()))
	if f.known && f.int() != t.int() {
		text += "(" + p.paint(p.tempColor(r.feelsC.int()), strconv.Itoa(f.int())) + ")"
	}

	return text + " " + unit
}

// tempScale holds the temperature colours of the v1 view: up to each Celsius
// value, the colour for a dark and for a light (inverted) background.
var tempScale = []struct {
	upTo        int
	dark, light uint32
}{
	{-16, 0xd700ff, 0x000000},
	{-13, 0xd75fff, 0x00005f},
	{-10, 0x0087ff, 0x000087},
	{-7, 0x00afff, 0x0000af},
	{-4, 0x00d7ff, 0x0000d7},
	{-1, 0x00ffff, 0x0000ff},
	{1, 0x00ffd7, 0x008787},
	{3, 0x00ffaf, 0x008700},
	{5, 0x00ff87, 0x00875f},
	{7, 0x00ff5f, 0x008787},
	{9, 0x00ff00, 0x00af00},
	{12, 0x5fff00, 0x00af5f},
	{15, 0x87ff00, 0x00af87},
	{18, 0xafff00, 0x00d700},
	{21, 0xd7ff00, 0x5f5f5f},
	{24, 0xffff00, 0x878700},
	{27, 0xffd700, 0x87875f},
	{30, 0xffaf00, 0x875f00},
	{33, 0xff8700, 0xd75f00},
	{36, 0xff5f00, 0x5f0000},
}

func (p painter) tempColor(celsius int) uint32 {
	for _, step := range tempScale {
		if celsius > step.upTo {
			continue
		}
		if p.opts.InvertedColors {
			return step.light
		}

		return step.dark
	}

	return 0xff0000
}

var windArrows = map[string]string{
	"N": "↓", "NNE": "↓", "NE": "↙", "ENE": "↙",
	"E": "←", "ESE": "←", "SE": "↖", "SSE": "↖",
	"S": "↑", "SSW": "↑", "SW": "↗", "WSW": "↗",
	"W": "→", "WNW": "→", "NW": "↘", "NNW": "↘",
}

// dumbWindArrows replace the diagonal arrows for terminals without them, as
// the v1 view does.
var dumbWindArrows = map[string]string{
	"N": "↓", "NNE": "↓", "NE": "╯", "ENE": "╯",
	"E": "←", "ESE": "←", "SE": "╮", "SSE": "╮",
	"S": "↑", "SSW": "↑", "SW": "╭", "WSW": "╭",
	"W": "→", "WNW": "→", "NW": "╰", "NNW": "╰",
}

func (p painter) wind(r reading) string {
	speed, gust, unit := r.windKmph, r.gustKmph, v1.UnitWind(0, p.opts.Lang)
	switch {
	case p.opts.UseMsForWind:
		speed, gust, unit = metersPerSecond(r.windKmph), metersPerSecond(r.gustKmph), v1.UnitWind(2, p.opts.Lang)
	case p.imperial():
		speed, gust, unit = r.windMiles, r.gustMiles, v1.UnitWind(1, p.opts.Lang)
	}
	text := missing
	if speed.known {
		text = strconv.Itoa(speed.int())
	}
	if speed.known && gust.known && gust.int() > speed.int() {
		text += "-" + strconv.Itoa(gust.int())
	}
	arrows := windArrows
	if p.opts.Dumb {
		arrows = dumbWindArrows
	}
	if arrow, ok := arrows[r.windDir]; ok {
		text = p.bold(arrow) + " " + text
	}

	return text + " " + unit
}

// metersPerSecond converts whole km/h to whole m/s, rounding down as v1 does.
func metersPerSecond(kmph value) value {
	return value{n: float64(kmph.int() * 1000 / 3600), known: kmph.known}
}

func (p painter) precipitation(r reading) string {
	amount := r.precipMM
	if p.imperial() {
		amount = r.precipIn
	}
	number := missing
	if amount.known {
		number = fmt.Sprintf("%.1f", amount.n)
	}
	if amount.n > 0 {
		color := uint32(0x5f87ff)
		if p.opts.InvertedColors {
			color = 0x0000d7
		}
		number = p.paint(color, number)
	}
	text := number + " " + v1.UnitRain(p.imperial(), p.opts.Lang)
	if r.chance.known {
		text += " | " + strconv.Itoa(r.chance.int()) + "%"
	}

	return text
}

func (p painter) paint(color uint32, s string) string {
	if !p.color() {
		return s
	}

	return fg(color) + s + "\033[0m"
}

// width is the number of terminal columns a string takes, colours aside.
func width(s string) int {
	return displaywidth.String(ansiEscape.ReplaceAllString(s, ""))
}

func pad(s string, n int) string {
	if w := width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}

	return s
}

// truncate shortens plain text to n columns, ending it with "…".
func truncate(s string, n int) string {
	return displaywidth.TruncateString(s, n, "…")
}
