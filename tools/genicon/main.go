// genicon rysuje ikonę aplikacji (zaokrąglony kwadrat z wykresem pierścieniowym)
// i zapisuje PNG w potrzebnych rozmiarach. Uruchamiane z build.ps1.
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

type rgba struct{ r, g, b, a float64 }

func lerp(a, b rgba, t float64) rgba {
	return rgba{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t, a.a + (b.a-a.a)*t}
}

func over(dst, src rgba) rgba {
	a := src.a + dst.a*(1-src.a)
	if a == 0 {
		return rgba{}
	}
	return rgba{
		(src.r*src.a + dst.r*dst.a*(1-src.a)) / a,
		(src.g*src.a + dst.g*dst.a*(1-src.a)) / a,
		(src.b*src.a + dst.b*dst.a*(1-src.a)) / a,
		a,
	}
}

func hex(h uint32) rgba {
	return rgba{float64(h>>16&0xff) / 255, float64(h>>8&0xff) / 255, float64(h&0xff) / 255, 1}
}

// sample zwraca kolor w punkcie (x,y) w układzie 0..1
func sample(x, y float64, pad float64) rgba {
	// zaokrąglony kwadrat
	s := 1 - 2*pad
	cx, cy := x-0.5, y-0.5
	half := s / 2
	rad := 0.22 * s
	qx := math.Abs(cx) - (half - rad)
	qy := math.Abs(cy) - (half - rad)
	d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - rad
	if d > 0 {
		return rgba{}
	}
	t := (x + y) / 2
	bg := lerp(hex(0x4F46E5), hex(0x0EA5E9), t)

	// pierścień
	r := math.Hypot(cx, cy) / s
	outer, inner := 0.34, 0.19
	if r <= outer && r >= inner {
		ang := math.Atan2(cy, cx)*180/math.Pi + 90 // 0 = góra, zgodnie z zegarem
		if ang < 0 {
			ang += 360
		}
		gap := 4.0
		segs := []struct {
			from, to float64
			c        rgba
		}{
			{0, 160, hex(0xFBBF24)},   // największy kawałek – wyróżniony
			{160, 255, hex(0xFFFFFF)}, // reszta
			{255, 315, rgba{1, 1, 1, 0.75}},
			{315, 360, rgba{1, 1, 1, 0.5}},
		}
		for _, sg := range segs {
			if ang >= sg.from+gap/2 && ang <= sg.to-gap/2 {
				// wysunięty największy segment
				return over(bg, sg.c)
			}
		}
	}
	// wysunięcie (lekko większy promień dla żółtego segmentu)
	if r > outer && r <= outer+0.05 {
		ang := math.Atan2(cy, cx)*180/math.Pi + 90
		if ang < 0 {
			ang += 360
		}
		if ang >= 2 && ang <= 158 {
			return over(bg, hex(0xFBBF24))
		}
	}
	return bg
}

func render(size int, pad float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 6
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var acc rgba
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					c := sample(x, y, pad)
					acc.r += c.r * c.a
					acc.g += c.g * c.a
					acc.b += c.b * c.a
					acc.a += c.a
				}
			}
			n := float64(ss * ss)
			a := acc.a / n
			var c color.NRGBA
			if acc.a > 0 {
				c = color.NRGBA{uint8(acc.r / acc.a * 255), uint8(acc.g / acc.a * 255), uint8(acc.b / acc.a * 255), uint8(a*255 + 0.5)}
			}
			img.SetNRGBA(px, py, c)
		}
	}
	return img
}

func save(path string, img image.Image) {
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	save(filepath.Join(root, "winres", "icon.png"), render(256, 0.03))
	save(filepath.Join(root, "winres", "icon16.png"), render(16, 0.0))
	save(filepath.Join(root, "winres", "icon32.png"), render(32, 0.0))
	save(filepath.Join(root, "winres", "icon48.png"), render(48, 0.02))
	save(filepath.Join(root, "shellext", "Assets", "StoreLogo.png"), render(50, 0.04))
	save(filepath.Join(root, "shellext", "Assets", "Square44x44Logo.png"), render(44, 0.04))
	save(filepath.Join(root, "shellext", "Assets", "Square150x150Logo.png"), render(150, 0.12))
	save(filepath.Join(root, "ui", "favicon.png"), render(64, 0.02))
}
