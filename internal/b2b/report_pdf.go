package b2b

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Drewron0/bioverse-backend/internal/platform/pdfkit"
)

// Report palette: deep sea navy for structure, reef teal for data, and
// status colors that read clearly when printed in grayscale too.
var (
	colNavy      = pdfkit.Hex("#0B3C49")
	colNavyLight = pdfkit.Hex("#14566A")
	colTeal      = pdfkit.Hex("#1F8A8A")
	colTealSoft  = pdfkit.Hex("#9ED8D3")
	colAqua      = pdfkit.Hex("#EAF5F4")
	colInk       = pdfkit.Hex("#1C2B33")
	colMuted     = pdfkit.Hex("#5E6E76")
	colRule      = pdfkit.Hex("#D5E1E2")
	colRowAlt    = pdfkit.Hex("#F5F9F9")
	colWhite     = pdfkit.Hex("#FFFFFF")
	colGreen     = pdfkit.Hex("#2E8B57")
	colAmber     = pdfkit.Hex("#C98A1B")
	colCoral     = pdfkit.Hex("#C8553D")
	colGrey      = pdfkit.Hex("#8A979D")
	colBarBase   = pdfkit.Hex("#C9D3D6")
)

const (
	marginX     = 40.0
	contentW    = pdfkit.PageWidth - 2*marginX
	footerTop   = pdfkit.PageHeight - 40
	bodyBottom  = footerTop - 14
	runningHead = 64.0 // where content starts on pages after the first
)

type reportWriter struct {
	doc  *pdfkit.Document
	page *pdfkit.Page
	y    float64
	p    *ESGExportPayload
}

// BuildESGPDF renders the audit-ready ESG & biodiversity impact report for a
// corporate partner: a cover summary with key results, the biodiversity
// indicator table and chart, geotagged field evidence (with photos when they
// were fetched), deployment sites and telemetry, methodology and sign-off.
func BuildESGPDF(p *ESGExportPayload) []byte {
	doc := pdfkit.New()
	doc.Title = fmt.Sprintf("%s - %s", nonEmpty(p.Title, "ESG Impact Report"), p.CompanyName)
	doc.Author = "BioVerse"
	doc.Subject = fmt.Sprintf("ESG and biodiversity impact report for %s, %s", p.CompanyName, p.PeriodLabel)

	w := &reportWriter{doc: doc, p: p}
	w.page = doc.AddPage()
	w.cover()
	w.keyResults()
	w.executiveSummary()
	w.indicators()
	w.evidence()
	w.sites()
	w.methodology()
	w.signOff()
	w.footers()
	return doc.Bytes(time.Now())
}

// ---------------------------------------------------------------- layout

func (w *reportWriter) newPage() {
	w.page = w.doc.AddPage()
	pg := w.page
	pg.Rect(0, 0, pdfkit.PageWidth, 6, colTeal)
	pg.Text(marginX, 30, pdfkit.Bold, 9, colNavy, pdfkit.Left, "BioVerse")
	pg.Text(marginX+pdfkit.Width("BioVerse", pdfkit.Bold, 9)+6, 30, pdfkit.Regular, 9, colMuted, pdfkit.Left, "ESG & Biodiversity Impact Report")
	pg.Text(pdfkit.PageWidth-marginX, 30, pdfkit.Regular, 9, colMuted, pdfkit.Right,
		pdfkit.Truncate(fmt.Sprintf("%s  |  %s", w.p.CompanyName, w.p.PeriodLabel), pdfkit.Regular, 9, 300))
	pg.Line(marginX, 40, pdfkit.PageWidth-marginX, 40, 0.6, colRule)
	w.y = runningHead
}

// ensure starts a new page when fewer than h points remain.
func (w *reportWriter) ensure(h float64) {
	if w.y+h > bodyBottom {
		w.newPage()
	}
}

func (w *reportWriter) section(title, intro string) {
	introLines := pdfkit.Wrap(intro, pdfkit.Regular, 9.5, contentW)
	need := 30.0 + float64(len(introLines))*13 + 60 // keep the heading with some content
	if intro == "" {
		need = 90
	}
	w.ensure(need)
	w.y += 14
	w.page.Rect(marginX, w.y-11, 3, 15, colTeal)
	w.page.Text(marginX+10, w.y, pdfkit.Bold, 13.5, colNavy, pdfkit.Left, title)
	w.y += 16
	if intro != "" {
		for _, l := range introLines {
			w.page.Text(marginX, w.y, pdfkit.Regular, 9.5, colMuted, pdfkit.Left, l)
			w.y += 13
		}
		w.y += 4
	}
}

func (w *reportWriter) paragraph(text string, size float64, c pdfkit.Color) {
	lead := size * 1.45
	for _, l := range pdfkit.Wrap(text, pdfkit.Regular, size, contentW) {
		w.ensure(lead)
		w.page.Text(marginX, w.y, pdfkit.Regular, size, c, pdfkit.Left, l)
		w.y += lead
	}
}

// ---------------------------------------------------------------- cover

func (w *reportWriter) cover() {
	pg, p := w.page, w.p
	const bandH = 196.0
	pg.Rect(0, 0, pdfkit.PageWidth, bandH, colNavy)
	// Layered "reef" shapes along the bottom edge of the band, clipped to it.
	pg.ClipRoundRect(0, 0, pdfkit.PageWidth, bandH, 0)
	pg.RoundRect(pdfkit.PageWidth-210, bandH-58, 260, 120, 60, colNavyLight)
	pg.RoundRect(pdfkit.PageWidth-120, bandH-96, 200, 160, 80, colTeal)
	pg.Restore()
	pg.Rect(0, bandH-4, pdfkit.PageWidth, 4, colTeal)

	pg.Text(marginX, 46, pdfkit.Bold, 12, colWhite, pdfkit.Left, "BioVerse")
	pg.Text(marginX+pdfkit.Width("BioVerse", pdfkit.Bold, 12)+8, 46, pdfkit.Regular, 10, colTealSoft, pdfkit.Left, "Ridge-to-Reef Conservation Platform")
	pg.Text(marginX, 80, pdfkit.Regular, 10, colTealSoft, pdfkit.Left, "ESG & Biodiversity Impact Report")

	ty := 104.0
	for i, l := range pdfkit.Wrap(nonEmpty(p.Title, "ESG Biodiversity Impact Report"), pdfkit.Bold, 21, contentW-120) {
		if i == 2 {
			break
		}
		pg.Text(marginX, ty, pdfkit.Bold, 21, colWhite, pdfkit.Left, l)
		ty += 25
	}
	company := p.CompanyName
	if t := strings.TrimSpace(p.OJKTicker); t != "" {
		company += "  (IDX: " + t + ")"
	}
	pg.Text(marginX, ty+6, pdfkit.Regular, 11.5, colWhite, pdfkit.Left, pdfkit.Truncate(company, pdfkit.Regular, 11.5, contentW-120))

	// Period chip on the right of the title block.
	chip := nonEmpty(p.PeriodLabel, "-")
	cw := pdfkit.Width(chip, pdfkit.Bold, 11) + 24
	pg.RoundRect(pdfkit.PageWidth-marginX-cw, 66, cw, 24, 12, colTeal)
	pg.Text(pdfkit.PageWidth-marginX-cw/2, 82, pdfkit.Bold, 11, colWhite, pdfkit.Center, chip)

	// Report facts.
	top := bandH + 18
	pg.RoundRect(marginX, top, contentW, 78, 8, colAqua)
	cells := [][2]string{
		{"Reporting period", nonEmpty(p.PeriodLabel, "-")},
		{"Disclosure framework", humanFramework(p.Framework)},
		{"Biodiversity standard", humanize(p.BiodiversityStd)},
		{"Report reference", shortRef(p.ReportID)},
		{"Issued", p.GeneratedAt.UTC().Format("2 January 2006")},
		{"Assurance grade", humanize(p.AssuranceGrade)},
		{"Auditor status", humanize(p.AuditorStatus)},
		{"Reporting frequency", humanize(nonEmpty(p.ReportingFrequency, "quarterly"))},
	}
	colW := contentW / 4
	for i, c := range cells {
		x := marginX + 14 + float64(i%4)*colW
		yy := top + 22 + float64(i/4)*34
		pg.Text(x, yy, pdfkit.Regular, 8, colMuted, pdfkit.Left, c[0])
		pg.Text(x, yy+13, pdfkit.Bold, 10, colInk, pdfkit.Left, pdfkit.Truncate(c[1], pdfkit.Bold, 10, colW-18))
	}
	w.y = top + 78 + 8
}

// ---------------------------------------------------------------- KPIs

type kpi struct {
	label, value, note string
	progress           float64 // 0..1, negative hides the bar
	good               bool
}

func (w *reportWriter) keyResults() {
	p := w.p
	w.section("Key results", "")
	survivalGood := p.BenchmarkRate == 0 || p.SurvivalRate >= p.BenchmarkRate
	targetSROI := p.TargetSROI
	if targetSROI <= 0 {
		targetSROI = p.SROIRatio
	}
	cards := []kpi{
		{
			label:    "Coral fragments planted",
			value:    thousands(int64(p.FragmentsTotal)),
			note:     fmt.Sprintf("%s of %s target", pct(ratio(float64(p.FragmentsTotal), float64(p.AnnualTarget))*100, 0), thousands(int64(p.AnnualTarget))),
			progress: ratio(float64(p.FragmentsTotal), float64(p.AnnualTarget)),
			good:     p.AnnualTarget == 0 || p.FragmentsTotal >= p.AnnualTarget,
		},
		{
			label:    "Survival rate",
			value:    pct(p.SurvivalRate, 1),
			note:     "Benchmark " + pct(p.BenchmarkRate, 1),
			progress: p.SurvivalRate / 100,
			good:     survivalGood,
		},
		{
			label:    "Social return (SROI)",
			value:    fmt.Sprintf("1 : %.2f", p.SROIRatio),
			note:     fmt.Sprintf("Target 1 : %.2f", targetSROI),
			progress: ratio(p.SROIRatio, targetSROI),
			good:     p.SROIRatio >= targetSROI,
		},
		{
			label:    "POJK 51 readiness",
			value:    pct(p.Pojk51Readiness, 0),
			note:     "Disclosure items met",
			progress: p.Pojk51Readiness / 100,
			good:     p.Pojk51Readiness >= 100,
		},
	}
	gap := 10.0
	cardW := (contentW - 3*gap) / 4
	const cardH = 92.0
	top := w.y
	for i, c := range cards {
		x := marginX + float64(i)*(cardW+gap)
		pg := w.page
		pg.RoundRect(x, top, cardW, cardH, 8, colWhite)
		pg.RoundRectStroke(x, top, cardW, cardH, 8, 0.8, colRule)
		pg.Rect(x, top+10, 3, 18, colTeal)
		pg.Text(x+12, top+23, pdfkit.Regular, 8.5, colMuted, pdfkit.Left, pdfkit.Truncate(c.label, pdfkit.Regular, 8.5, cardW-20))
		pg.Text(x+12, top+50, pdfkit.Bold, 19, colNavy, pdfkit.Left, pdfkit.Truncate(c.value, pdfkit.Bold, 19, cardW-20))
		pg.Text(x+12, top+66, pdfkit.Regular, 8, colMuted, pdfkit.Left, pdfkit.Truncate(c.note, pdfkit.Regular, 8, cardW-20))
		if c.progress >= 0 {
			barW := cardW - 24
			pg.RoundRect(x+12, top+76, barW, 5, 2.5, colAqua)
			fill := colTeal
			if !c.good {
				fill = colAmber
			}
			pg.RoundRect(x+12, top+76, math.Max(5, barW*math.Min(1, c.progress)), 5, 2.5, fill)
		}
	}
	w.y = top + cardH + 6
}

func (w *reportWriter) executiveSummary() {
	w.section("Executive summary", "")
	w.paragraph(executiveSummaryText(w.p), 10, colInk)
	w.y += 4
}

func executiveSummaryText(p *ESGExportPayload) string {
	var b strings.Builder
	period := nonEmpty(p.PeriodLabel, "this reporting period")
	fmt.Fprintf(&b, "During %s, %s sponsored %s coral fragments through BioVerse", period, p.CompanyName, thousands(int64(p.FragmentsTotal)))
	if p.AnnualTarget > 0 {
		fmt.Fprintf(&b, ", reaching %s of its annual target of %s", pct(ratio(float64(p.FragmentsTotal), float64(p.AnnualTarget))*100, 0), thousands(int64(p.AnnualTarget)))
	}
	b.WriteString(". ")
	if p.SurvivalRate > 0 {
		cmp := "above"
		switch {
		case math.Abs(p.SurvivalRate-p.BenchmarkRate) < 0.05:
			cmp = "in line with"
		case p.SurvivalRate < p.BenchmarkRate:
			cmp = "below"
		}
		fmt.Fprintf(&b, "Monitored fragments show a survival rate of %s, %s the %s survival benchmark. ", pct(p.SurvivalRate, 1), cmp, pct(p.BenchmarkRate, 1))
	}
	if p.SROIRatio > 0 {
		fmt.Fprintf(&b, "The estimated social return on investment is 1 : %.2f: each unit of sponsorship value is estimated to return %.2f units of social and ecosystem value. ", p.SROIRatio, p.SROIRatio)
	}
	if n := len(p.Metrics); n > 0 {
		counts := map[string]int{}
		for _, m := range p.Metrics {
			counts[strings.ToLower(m.Status)]++
		}
		fmt.Fprintf(&b, "%d of %d biodiversity indicators are compliant", counts["compliant"], n)
		var rest []string
		if c := counts["at_risk"]; c > 0 {
			rest = append(rest, fmt.Sprintf("%d at risk", c))
		}
		if c := counts["non_compliant"]; c > 0 {
			rest = append(rest, fmt.Sprintf("%d non-compliant", c))
		}
		if c := counts["pending_data"]; c > 0 {
			rest = append(rest, fmt.Sprintf("%d awaiting data", c))
		}
		if len(rest) > 0 {
			b.WriteString(" (" + strings.Join(rest, ", ") + ")")
		}
		b.WriteString(". ")
	}
	if n := len(p.Evidences); n > 0 {
		fmt.Fprintf(&b, "These results are supported by %d geotagged field photo records captured by BioVerse divers.", n)
	} else {
		b.WriteString("Geotagged field photos will be added as monitoring milestones are completed.")
	}
	return b.String()
}

// ---------------------------------------------------------------- tables

type column struct {
	title string
	width float64
	align pdfkit.Align
}

type cell struct {
	text   string
	bold   bool
	status string // non-empty draws a colored status pill instead of text
}

func (w *reportWriter) table(cols []column, rows [][]cell) {
	const headH, rowH = 22.0, 20.0
	drawHead := func() {
		pg := w.page
		pg.Rect(marginX, w.y, contentW, headH, colNavy)
		x := marginX
		for _, c := range cols {
			tx := x + 8
			if c.align == pdfkit.Right {
				tx = x + c.width - 8
			} else if c.align == pdfkit.Center {
				tx = x + c.width/2
			}
			pg.Text(tx, w.y+14.5, pdfkit.Bold, 8, colWhite, c.align, c.title)
			x += c.width
		}
		w.y += headH
	}
	w.ensure(headH + rowH*2)
	drawHead()
	for i, r := range rows {
		if w.y+rowH > bodyBottom {
			w.newPage()
			drawHead()
		}
		pg := w.page
		if i%2 == 1 {
			pg.Rect(marginX, w.y, contentW, rowH, colRowAlt)
		}
		x := marginX
		for j, c := range cols {
			v := r[j]
			if v.status != "" {
				label, col := statusStyle(v.status)
				pw := pdfkit.Width(label, pdfkit.Bold, 7.5) + 14
				px := x + 8
				if c.align == pdfkit.Center {
					px = x + (c.width-pw)/2
				}
				pg.RoundRect(px, w.y+4.5, pw, 11, 5.5, col)
				pg.Text(px+pw/2, w.y+12.6, pdfkit.Bold, 7.5, colWhite, pdfkit.Center, label)
			} else {
				f := pdfkit.Regular
				if v.bold {
					f = pdfkit.Bold
				}
				txt := pdfkit.Truncate(v.text, f, 8.5, c.width-14)
				tx := x + 8
				if c.align == pdfkit.Right {
					tx = x + c.width - 8
				} else if c.align == pdfkit.Center {
					tx = x + c.width/2
				}
				pg.Text(tx, w.y+13.3, f, 8.5, colInk, c.align, txt)
			}
			x += c.width
		}
		w.y += rowH
	}
	w.page.Line(marginX, w.y, marginX+contentW, w.y, 0.8, colRule)
	w.y += 10
}

func (w *reportWriter) emptyNote(text string) {
	w.ensure(40)
	w.page.RoundRect(marginX, w.y, contentW, 30, 6, colAqua)
	w.page.Text(marginX+14, w.y+19, pdfkit.Regular, 9.5, colMuted, pdfkit.Left, text)
	w.y += 40
}

// ---------------------------------------------------------------- indicators

func (w *reportWriter) indicators() {
	p := w.p
	w.section("Biodiversity indicators", fmt.Sprintf(
		"Indicators are reported against your disclosure framework (%s) and biodiversity standard (%s). Variance compares the current value with the baseline.",
		humanFramework(p.Framework), humanize(p.BiodiversityStd)))
	if len(p.Metrics) == 0 {
		w.emptyNote("No biodiversity indicators have been recorded for this period yet.")
		return
	}
	cols := []column{
		{"Indicator", 160, pdfkit.Left},
		{"Unit", 50, pdfkit.Left},
		{"Baseline", 60, pdfkit.Right},
		{"Current", 60, pdfkit.Right},
		{"Target", 60, pdfkit.Right},
		{"Variance", 62, pdfkit.Right},
		{"Status", contentW - 452, pdfkit.Center},
	}
	var rows [][]cell
	for _, m := range p.Metrics {
		rows = append(rows, []cell{
			{text: m.IndicatorName, bold: true},
			{text: m.Unit},
			{text: num(m.BaselineValue)},
			{text: num(m.CurrentValue), bold: true},
			{text: num(m.TargetValue)},
			{text: percentText(signed(m.VariancePercentage))},
			{status: nonEmpty(m.Status, "pending_data")},
		})
	}
	w.table(cols, rows)
	w.indicatorChart()
}

// indicatorChart draws baseline, current and target for each indicator on a
// shared 0..max scale per row, so progress toward target is visible at a glance.
func (w *reportWriter) indicatorChart() {
	p := w.p
	const rowH = 30.0
	labelW := 170.0
	barX := marginX + labelW
	barW := contentW - labelW - 60
	h := 34 + float64(len(p.Metrics))*rowH
	w.ensure(math.Min(h, 34+3*rowH))
	pg := w.page
	pg.Text(marginX, w.y+8, pdfkit.Bold, 10, colNavy, pdfkit.Left, "Progress toward target")
	// Legend
	lx := pdfkit.PageWidth - marginX
	for _, it := range []struct {
		label string
		col   pdfkit.Color
		mark  bool
	}{{"Target", colNavy, true}, {"Current", colTeal, false}, {"Baseline", colBarBase, false}} {
		lw := pdfkit.Width(it.label, pdfkit.Regular, 8)
		lx -= lw
		pg.Text(lx, w.y+8, pdfkit.Regular, 8, colMuted, pdfkit.Left, it.label)
		lx -= 14
		if it.mark {
			pg.Rect(lx+4, w.y-1, 2, 11, it.col)
		} else {
			pg.RoundRect(lx, w.y+1, 10, 7, 2, it.col)
		}
		lx -= 12
	}
	w.y += 22
	for _, m := range p.Metrics {
		if w.y+rowH > bodyBottom {
			w.newPage()
		}
		pg = w.page
		base, cur, tgt := parseNum(m.BaselineValue), parseNum(m.CurrentValue), parseNum(m.TargetValue)
		maxV := math.Max(base, math.Max(cur, tgt))
		if maxV <= 0 {
			maxV = 1
		}
		pg.Text(marginX, w.y+9, pdfkit.Regular, 8.5, colInk, pdfkit.Left, pdfkit.Truncate(m.IndicatorName, pdfkit.Regular, 8.5, labelW-10))
		pg.Text(marginX, w.y+20, pdfkit.Regular, 7.5, colMuted, pdfkit.Left, m.Unit)
		pg.RoundRect(barX, w.y+2, barW, 7, 2, colAqua)
		pg.RoundRect(barX, w.y+2, math.Max(3, barW*base/maxV), 7, 2, colBarBase)
		curCol := colTeal
		if strings.EqualFold(m.Status, "at_risk") {
			curCol = colAmber
		} else if strings.EqualFold(m.Status, "non_compliant") {
			curCol = colCoral
		}
		pg.RoundRect(barX, w.y+12, math.Max(3, barW*cur/maxV), 9, 2, curCol)
		tx := barX + barW*tgt/maxV
		pg.Rect(tx-1, w.y-1, 2, 25, colNavy)
		pg.Text(barX+barW+10, w.y+19, pdfkit.Bold, 8.5, colInk, pdfkit.Left, num(m.CurrentValue))
		w.y += rowH
	}
	w.y += 4
}

// ---------------------------------------------------------------- evidence

func (w *reportWriter) evidence() {
	p := w.p
	w.section("Field evidence",
		"Milestone photos are taken on site by BioVerse divers at each monitoring check. GPS positions come from the camera's EXIF data when the camera records them.")
	if len(p.Evidences) == 0 {
		w.emptyNote("No milestone photos have been attached to your sponsored sites yet.")
		return
	}
	w.photoGrid()
	cols := []column{
		{"Month", 44, pdfkit.Center},
		{"Milestone", 138, pdfkit.Left},
		{"Frame", 58, pdfkit.Left},
		{"GPS position", 112, pdfkit.Left},
		{"Depth", 44, pdfkit.Right},
		{"Captured", 72, pdfkit.Left},
		{"Health", contentW - 468, pdfkit.Center},
	}
	var rows [][]cell
	for _, ev := range p.Evidences {
		health := "stressed"
		if ev.IsVerifiedHealthy {
			health = "healthy"
		}
		rows = append(rows, []cell{
			{text: strconv.Itoa(int(ev.MilestoneMonth))},
			{text: nonEmpty(ev.MilestoneTitle, "Milestone photo"), bold: true},
			{text: nonEmpty(ev.FrameCode, "-")},
			{text: gps(ev.GPSLatitude, ev.GPSLongitude)},
			{text: depth(ev.DepthMeters)},
			{text: shortDate(ev.CapturedAt)},
			{status: health},
		})
	}
	w.table(cols, rows)
}

func (w *reportWriter) photoGrid() {
	p := w.p
	type shot struct {
		name  string
		w, h  int
		label string
		sub   string
	}
	var shots []shot
	for _, ev := range p.Evidences {
		data, ok := p.Photos[ev.ID]
		if !ok || len(shots) == 4 {
			continue
		}
		name, iw, ih, err := w.doc.AddJPEG(data)
		if err != nil {
			continue
		}
		shots = append(shots, shot{name, iw, ih,
			fmt.Sprintf("Month %d: %s", ev.MilestoneMonth, nonEmpty(ev.MilestoneTitle, "Milestone")),
			strings.TrimSpace(gps(ev.GPSLatitude, ev.GPSLongitude) + "   " + depth(ev.DepthMeters))})
	}
	if len(shots) == 0 {
		return
	}
	gap := 10.0
	cellW := (contentW - gap) / 2
	const imgH = 150.0
	for i, s := range shots {
		if i%2 == 0 {
			w.ensure(imgH + 40)
		}
		x := marginX + float64(i%2)*(cellW+gap)
		top := w.y
		pg := w.page
		pg.RoundRect(x, top, cellW, imgH, 6, colAqua)
		// Cover-fit the photo into the box, cropping the overflow.
		scale := math.Max(cellW/float64(s.w), imgH/float64(s.h))
		dw, dh := float64(s.w)*scale, float64(s.h)*scale
		pg.ClipRoundRect(x, top, cellW, imgH, 6)
		pg.Image(s.name, x+(cellW-dw)/2, top+(imgH-dh)/2, dw, dh)
		pg.Restore()
		pg.Text(x, top+imgH+13, pdfkit.Bold, 8.5, colInk, pdfkit.Left, pdfkit.Truncate(s.label, pdfkit.Bold, 8.5, cellW))
		pg.Text(x, top+imgH+25, pdfkit.Regular, 7.5, colMuted, pdfkit.Left, pdfkit.Truncate(s.sub, pdfkit.Regular, 7.5, cellW))
		if i%2 == 1 || i == len(shots)-1 {
			w.y = top + imgH + 36
		}
	}
}

// ---------------------------------------------------------------- sites

func (w *reportWriter) sites() {
	p := w.p
	if len(p.Frames) == 0 && p.Telemetry == nil {
		return
	}
	w.section("Restoration sites", "Spider frames sponsored by your company and the latest oceanographic reading recorded for these sites.")
	if len(p.Frames) > 0 {
		cols := []column{
			{"Frame", 66, pdfkit.Left},
			{"Zone", 130, pdfkit.Left},
			{"Depth", 46, pdfkit.Right},
			{"GPS position", 120, pdfkit.Left},
			{"Fragments", 76, pdfkit.Right},
			{"Condition", contentW - 438, pdfkit.Center},
		}
		var rows [][]cell
		for _, f := range p.Frames {
			rows = append(rows, []cell{
				{text: f.FrameCode, bold: true},
				{text: nonEmpty(f.ZoneName, f.ZoneID)},
				{text: depth(f.DepthMeters)},
				{text: gps(f.Latitude, f.Longitude)},
				{text: fmt.Sprintf("%s / %s", thousands(int64(f.FragmentsPlanted)), thousands(int64(f.MaxCapacityFragments)))},
				{status: nonEmpty(f.HealthStatus, "healthy")},
			})
		}
		w.table(cols, rows)
	}
	if t := p.Telemetry; t != nil {
		w.ensure(70)
		top := w.y
		pg := w.page
		pg.RoundRect(marginX, top, contentW, 58, 8, colAqua)
		items := [][2]string{
			{"Water temperature", unitVal(t.WaterTemperatureCelsius, " °C")},
			{"Thermal status", humanize(nonEmpty(t.TemperatureStatus, "normal"))},
			{"Salinity", unitVal(t.SalinityPSU, " PSU")},
			{"Visibility", unitVal(t.VisibilityMeters, " m")},
		}
		colW := contentW / 4
		for i, it := range items {
			x := marginX + 14 + float64(i)*colW
			pg.Text(x, top+20, pdfkit.Regular, 8, colMuted, pdfkit.Left, it[0])
			pg.Text(x, top+36, pdfkit.Bold, 12, colNavy, pdfkit.Left, it[1])
		}
		station := strings.TrimSpace(nonEmpty(t.ZoneName, t.ZoneID))
		if t.CameraStationCode != "" {
			station += ", station " + t.CameraStationCode
		}
		pg.Text(marginX+14, top+50, pdfkit.Regular, 7.5, colMuted, pdfkit.Left,
			pdfkit.Truncate(fmt.Sprintf("Recorded %s at %s", shortDate(t.RecordedAt), station), pdfkit.Regular, 7.5, contentW-28))
		w.y = top + 68
	}
}

// ---------------------------------------------------------------- methodology & sign-off

func (w *reportWriter) methodology() {
	p := w.p
	w.section("Methodology and data integrity", "")
	items := []string{
		"Fragment counts come from BioVerse field records of coral fragments planted on the spider frames your company sponsors.",
		"Survival rate is the latest survival indicator recorded for your company. Until one is recorded, the survival benchmark set in your company profile is shown, and the benchmark is the rate agreed for your programme.",
		"SROI is calculated as fragments planted x survival rate x an estimated annual ecosystem value of USD 16.25 per surviving coral (reef fisheries, coastal protection and tourism), divided by the total value of your active sponsorship contracts. When there is not enough contract data yet, the target SROI in your profile is shown.",
		"Each photo record keeps the GPS position, depth and capture date of the photo. The photo index and EXIF records are included in the visual archive ZIP.",
	}
	for _, it := range items {
		lines := pdfkit.Wrap(it, pdfkit.Regular, 9.5, contentW-16)
		w.ensure(float64(len(lines))*13.5 + 4)
		w.page.Circle(marginX+3, w.y-3.2, 2, colTeal)
		for _, l := range lines {
			w.page.Text(marginX+14, w.y, pdfkit.Regular, 9.5, colInk, pdfkit.Left, l)
			w.y += 13.5
		}
		w.y += 3
	}
	csv := BuildESGCSV(p)
	sum := sha256.Sum256(csv)
	w.ensure(42)
	w.y += 4
	w.page.RoundRect(marginX, w.y, contentW, 34, 6, colAqua)
	w.page.Text(marginX+14, w.y+14, pdfkit.Regular, 8, colMuted, pdfkit.Left, "Dataset fingerprint (SHA-256 of the accompanying CSV dataset)")
	w.page.Text(marginX+14, w.y+26, pdfkit.Bold, 8, colInk, pdfkit.Left, hex.EncodeToString(sum[:]))
	w.y += 44
}

func (w *reportWriter) signOff() {
	w.ensure(140) // heading and signature boxes stay on one page
	w.section("Approval", "")
	gap := 14.0
	boxW := (contentW - 2*gap) / 3
	top := w.y
	roles := [][2]string{
		{"Prepared by", "BioVerse Impact & Field Operations"},
		{"Reviewed by", w.p.CompanyName + " ESG lead"},
		{"Assured by", "Independent auditor"},
	}
	for i, r := range roles {
		x := marginX + float64(i)*(boxW+gap)
		pg := w.page
		pg.Text(x, top+10, pdfkit.Regular, 8, colMuted, pdfkit.Left, r[0])
		pg.Line(x, top+58, x+boxW, top+58, 0.8, colInk)
		pg.Text(x, top+72, pdfkit.Bold, 8.5, colInk, pdfkit.Left, pdfkit.Truncate(r[1], pdfkit.Bold, 8.5, boxW))
		pg.Text(x, top+85, pdfkit.Regular, 8, colMuted, pdfkit.Left, "Name, signature and date")
	}
	w.y = top + 96
}

func (w *reportWriter) footers() {
	pages := w.doc.Pages()
	left := fmt.Sprintf("%s  |  Report %s", w.p.CompanyName, shortRef(w.p.ReportID))
	for i, pg := range pages {
		pg.Line(marginX, footerTop, pdfkit.PageWidth-marginX, footerTop, 0.6, colRule)
		pg.Text(marginX, footerTop+14, pdfkit.Regular, 7.5, colMuted, pdfkit.Left, pdfkit.Truncate(left, pdfkit.Regular, 7.5, 380))
		pg.Text(pdfkit.PageWidth-marginX, footerTop+14, pdfkit.Regular, 7.5, colMuted, pdfkit.Right, fmt.Sprintf("Page %d of %d", i+1, len(pages)))
	}
}

// ---------------------------------------------------------------- formatting

func statusStyle(s string) (string, pdfkit.Color) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "compliant":
		return "Compliant", colGreen
	case "at_risk":
		return "At risk", colAmber
	case "non_compliant":
		return "Non-compliant", colCoral
	case "pending_data":
		return "Pending data", colGrey
	case "healthy":
		return "Healthy", colGreen
	case "recovering":
		return "Recovering", colTeal
	case "stressed", "bleaching":
		return humanize(s), colAmber
	case "diseased", "critical", "dead":
		return humanize(s), colCoral
	default:
		return humanize(s), colGrey
	}
}

func humanize(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", " "))
	if s == "" {
		return "-"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func humanFramework(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "POJK_51_2017":
		return "POJK 51/2017"
	case "":
		return "-"
	}
	return strings.ReplaceAll(s, "_", " ")
}

func shortRef(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 8 {
		return strings.ToUpper(id[:8])
	}
	if id == "" {
		return "-"
	}
	return strings.ToUpper(id)
}

func ratio(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return a / b
}

func pct(v float64, decimals int) string {
	return strconv.FormatFloat(v, 'f', decimals, 64) + "%"
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// parseNum reads the first number in s, ignoring units, comparison signs and
// thousands separators, so "1,180 g/100m2" and "> 30.0%" both parse.
func parseNum(s string) float64 {
	v, _ := strconv.ParseFloat(cleanNum(s), 64)
	return v
}

func cleanNum(s string) string {
	var b strings.Builder
	started := false
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9', r == '.':
			b.WriteRune(r)
			started = true
		case r == '-' && !started:
			b.WriteRune(r)
		case r == ',' && started:
			// thousands separator
		case started:
			return b.String()
		}
	}
	return b.String()
}

// num prints a decimal string with at most two decimals and no trailing zeros.
func num(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	if strings.ContainsAny(s, "<>%") || strings.ContainsFunc(s, func(r rune) bool { return r > 127 || (r >= 'a' && r <= 'z') }) {
		return strings.TrimSpace(s) // already formatted for people, keep as written
	}
	v, err := strconv.ParseFloat(cleanNum(s), 64)
	if err != nil {
		return s
	}
	out := strconv.FormatFloat(v, 'f', 2, 64)
	out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	if i := strings.Index(out, "."); i < 0 && math.Abs(v) >= 1000 {
		return thousands(int64(v))
	}
	return out
}

func signed(s string) string {
	if strings.HasPrefix(strings.TrimSpace(s), "+") {
		return strings.TrimSpace(s)
	}
	v := parseNum(s)
	if v > 0 {
		return "+" + num(s)
	}
	return num(s)
}

func gps(lat, lng string) string {
	if strings.TrimSpace(lat) == "" || strings.TrimSpace(lng) == "" {
		return "-"
	}
	la, lo := parseNum(lat), parseNum(lng)
	ns, ew := "N", "E"
	if la < 0 {
		ns = "S"
	}
	if lo < 0 {
		ew = "W"
	}
	return fmt.Sprintf("%.4f° %s, %.4f° %s", math.Abs(la), ns, math.Abs(lo), ew)
}

func depth(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return num(s) + " m"
}

func unitVal(s, unit string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return num(s) + unit
}

func shortDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format("2 Jan 2006")
		}
	}
	return s
}

func percentText(s string) string {
	if s == "-" || strings.HasSuffix(s, "%") {
		return s
	}
	return s + "%"
}
