package v4

import "math"

// Scene size in pixels. In a terminal one upper-half block (▀) shows two
// pixel rows, so a scene takes 32 columns and 12 lines.
const (
	sceneWidth  = 32
	sceneHeight = 24
)

// sky is the kind of weather a scene paints.
type sky int

const (
	skyClear sky = iota
	skyPartly
	skyCloudy
	skyOvercast
	skyDrizzle
	skyRain
	skyHeavy
	skySleet
	skySnow
)

// light is the time of day a scene paints.
type light int

const (
	lightNight light = iota
	lightMorning
	lightDay
	lightEvening
)

// moment holds everything the scene of one card depends on.
type moment struct {
	sky        sky
	cloudCover int // percent
	humidity   int // percent
	windKmph   float64
	isDay      bool
	hour       int // local hour, 0..23
	moonPhase  int // 0 new, 2 first quarter, 4 full, 6 last quarter
	fog        bool
}

// picture is a painted scene: a colour for every pixel, and whether the pixel
// holds something drawn on the sky (for monochrome output).
type picture struct {
	pixels [sceneHeight][sceneWidth]uint32
	ink    [sceneHeight][sceneWidth]bool
}

// skyRows is the height of the sky; the ground is below it.
const skyRows = 22

func (m moment) light() light {
	if !m.isDay {
		return lightNight
	}
	switch {
	case m.hour <= 9: // the morning photo of a day is at 09:00
		return lightMorning
	case m.hour >= 17:
		return lightEvening
	default:
		return lightDay
	}
}

// overcast is the number of clouds that turns the whole sky grey.
const overcast = 4

// clouds returns how many cloud sprites the scene shows; 4 means a grey,
// overcast sky without the sun, moon or stars.
func (m moment) clouds() int {
	switch m.sky {
	case skyClear:
		return 0
	case skyPartly:
		if m.cloudCover < 40 {
			return 1
		}
		return 2
	case skyCloudy:
		return 3
	case skyOvercast, skyDrizzle, skyRain, skyHeavy, skySleet, skySnow:
		return overcast
	default:
		return overcast
	}
}

// mix blends two colours channel by channel: (p × (s - n) + q × n + s / 2) / s.
func mix(p, q uint32, n, s int) uint32 {
	var out uint32
	for shift := 16; shift >= 0; shift -= 8 {
		a, b := int(p>>uint(shift)&255), int(q>>uint(shift)&255)
		out |= uint32((a*(s-n)+b*n+s/2)/s) << uint(shift)
	}
	return out
}

var skyStops = [4][3]uint32{
	lightNight:   {0x111934, 0x1c2a50, 0x38466b},
	lightMorning: {0x758cc5, 0xedbba1, 0xfbd7a8},
	lightDay:     {0x558cd2, 0x79a9df, 0xa6cdec},
	lightEvening: {0x866fa1, 0xd99783, 0xf6bd8d},
}

var cloudSprite = [...]string{
	"...##.##...",
	".#########.",
	"###########",
}

var cloudAnchors = [4][2]int{{17, 2}, {1, 4}, {3, 10}, {18, 9}}

// paint draws the 32 x 24 pixel-art scene of one moment, layer by layer.
func paint(m moment) picture {
	var p picture

	p.paintSky(m)
	if m.clouds() < overcast {
		if m.isDay {
			p.paintSun(m.light())
		} else {
			p.paintMoon(m.moonPhase)
		}
	}
	p.paintClouds(m)
	p.paintPrecipitation(m.sky)
	if m.humidity >= 92 || m.fog {
		p.paintHaze(m.isDay)
	}
	if m.windKmph/3.6 >= 6 { // m/s
		p.paintWind()
	}
	p.paintGround(m)

	return p
}

// put draws one pixel on the sky; pixels outside the scene are dropped.
func (p *picture) put(x, y int, color uint32) {
	if x >= 0 && x < sceneWidth && y >= 0 && y < sceneHeight {
		p.pixels[y][x] = color
		p.ink[y][x] = true
	}
}

// paintSky fills the sky with a gradient that changes on every row.
func (p *picture) paintSky(m moment) {
	stops := skyStops[m.light()]
	if m.clouds() == overcast {
		stops = [3]uint32{0x64758a, 0x8496a6, 0xa9b6c0}
		if !m.isDay {
			stops = [3]uint32{0x182033, 0x29364a, 0x43546a}
		}
	}
	for y := range skyRows {
		color := mix(stops[0], stops[1], y, 10)
		if y > 10 {
			color = mix(stops[1], stops[2], y-10, 11)
		}
		for x := range sceneWidth {
			p.pixels[y][x] = color
		}
	}
}

// paintMoon draws the stars and the moon, a 7 x 7 square lit by columns whose
// dark part stays visible.
func (p *picture) paintMoon(phase int) {
	for _, star := range [][2]int{{2, 2}, {14, 3}, {23, 2}, {28, 6}} {
		p.put(star[0], star[1], 0xdce1ff)
	}
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			color := uint32(0x4b5577)
			if moonLit(phase, dx) {
				color = 0xf4ebc9
			}
			p.put(8+dx, 7+dy, color)
		}
	}
}

// paintSun draws the sun with four rays: low on the left in the morning, high
// by day and low on the right in the evening.
func (p *picture) paintSun(lit light) {
	cx, cy := 10, 6
	switch lit {
	case lightMorning:
		cx, cy = 6, 12
	case lightEvening:
		cx, cy = 25, 12
	case lightNight, lightDay:
	}
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			if dx*dx+dy*dy <= 9 {
				p.put(cx+dx, cy+dy, 0xffd35c)
			}
		}
	}
	for _, d := range [][2]int{{5, 0}, {-5, 0}, {0, 5}, {0, -5}} {
		p.put(cx+d[0], cy+d[1], 0xffe598)
	}
}

// cloudColors returns the colours of a cloud and of its bottom row.
func cloudColors(m moment) (uint32, uint32) {
	grey := m.clouds() == overcast
	switch {
	case m.sky == skyHeavy && m.isDay:
		return 0x737985, 0x575e6b
	case grey && m.isDay:
		return 0xc3cad2, 0x9aa6b3
	case grey:
		return 0x8090a2, 0x627389
	case m.isDay:
		return 0xeff2f6, 0xced5df
	default:
		return 0x616879, 0x4e5363
	}
}

// paintClouds covers the sun, the moon and the stars with clouds.
func (p *picture) paintClouds(m moment) {
	top, bottom := cloudColors(m)
	for _, anchor := range cloudAnchors[:m.clouds()] {
		for y, row := range cloudSprite {
			color := top
			if y == len(cloudSprite)-1 {
				color = bottom
			}
			for x, ch := range row {
				if ch == '#' {
					p.put(anchor[0]+x, anchor[1]+y, color)
				}
			}
		}
	}
}

// falls tells whether a drop of rain or a flake of snow is at a pixel.
func falls(s sky, x, y int) (bool, bool) {
	k := (y + 2*x) % 4
	switch s {
	case skyDrizzle:
		return x%6 == 1 && k == 0, false
	case skyRain:
		return x%4 == 1 && k <= 1, false
	case skyHeavy:
		return x%2 == 1 && k <= 2, false
	case skySleet:
		return x%6 == 1 && k == 0, x%6 == 4 && (y+x/6)%3 == 0
	case skySnow:
		return false, x%4 == 2 && (y+x/4)%3 == 0
	case skyClear, skyPartly, skyCloudy, skyOvercast:
		return false, false
	default:
		return false, false
	}
}

// paintPrecipitation draws rain and snow in rows 14..20.
func (p *picture) paintPrecipitation(s sky) {
	for y := 14; y <= 20; y++ {
		for x := range sceneWidth {
			rain, snow := falls(s, x, y)
			if rain {
				p.put(x, y, 0x7fb7ef)
			}
			if snow {
				p.put(x, y, 0xf5f6fa)
			}
		}
	}
}

// paintHaze tints what is already there near the ground.
func (p *picture) paintHaze(isDay bool) {
	haze := uint32(0xd6dee2)
	if !isDay {
		haze = 0x92a3b4
	}
	for y := 18; y <= 21; y++ {
		for x := range sceneWidth {
			p.pixels[y][x] = mix(p.pixels[y][x], haze, y-17, 16)
		}
	}
}

// paintWind draws two streaks.
func (p *picture) paintWind() {
	const streak = 0xd4dde4
	for x := 23; x <= 27; x++ {
		p.put(x, 16, streak)
	}
	for x := 19; x <= 23; x++ {
		p.put(x, 18, streak)
	}
}

// paintGround draws grass, or a white ground under snow and sleet.
func (p *picture) paintGround(m moment) {
	white := m.sky == skySleet || m.sky == skySnow
	ground, base := uint32(0x527742), uint32(0x3e6038)
	switch {
	case white && m.isDay:
		ground, base = 0xc9d3db, 0xa4b2bc
	case white:
		ground, base = 0x8396aa, 0x637487
	case !m.isDay:
		ground, base = 0x293c35, 0x202f2a
	}
	for x := range sceneWidth {
		p.put(x, skyRows, ground)
		p.put(x, skyRows+1, base)
	}
}

// moonLit tells whether column dx (-3..3) of the moon is lit in a phase
// (0..7). Waxing lights the right side, waning the left.
func moonLit(phase, dx int) bool {
	switch phase {
	case 1:
		return 2*dx > 3
	case 2:
		return dx >= 0
	case 3:
		return 2*dx >= -3
	case 4:
		return true
	case 5:
		return 2*dx <= 3
	case 6:
		return dx <= 0
	case 7:
		return 2*dx < -3
	default:
		return false
	}
}

// moonPhaseAt estimates the phase (0..7) for a Unix time, counting mean
// synodic months from the new moon of 2000-01-06.
func moonPhaseAt(unix int64) int {
	cycles := (float64(unix) - 947182440) / (29.530588853 * 86400)
	return int(math.Floor(8*(cycles-math.Floor(cycles))+0.5)) % 8
}
