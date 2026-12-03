package documents

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"ispilolite/internal/models"
	"ispilolite/internal/utils"
)

type Store struct{ Root string }

func NewStore() *Store {
	root := strings.TrimSpace(os.Getenv("DOCUMENT_STORAGE_ROOT"))
	if root == "" {
		root = "storage/documents"
	}
	return &Store{Root: root}
}

func (s *Store) SaveQuotation(q *models.Quotation) (*models.Document, error) {
	if err := os.MkdirAll(s.Root, 0750); err != nil {
		return nil, err
	}
	name := q.ID + ".pdf"
	path := filepath.Join(s.Root, name)
	if err := os.WriteFile(path, quotationPDF(q), 0600); err != nil {
		return nil, err
	}
	createdAt := q.UpdatedAt
	if createdAt.IsZero() {
		createdAt = q.CreatedAt
	}
	return &models.Document{ID: uuid.NewString(), OwnerID: q.IssuerID, QuotationID: q.ID,
		StoragePath: path, FileName: "quotation-" + q.QuotationNumber + ".pdf",
		ContentType: "application/pdf", Visibility: "PRIVATE", CreatedAt: createdAt}, nil
}

// quotationPDF renders a restrained A4 business quotation inspired by real
// Kenyan ISP quotations: clear issuer/customer blocks, an itemized table,
// prominent total, terms, signatures, Ispilo watermark, and liability notice.
// Remote logos are deliberately not fetched by the API, avoiding SSRF.
func quotationPDF(q *models.Quotation) []byte {
	r := newQuotationRenderer(q)
	r.render()
	return r.pdf()
}

const (
	pageWidth  = 612.0
	pageHeight = 792.0
	leftMargin = 48.0
	rightEdge  = 564.0
	footerTop  = 704.0
)

type pdfColor struct{ r, g, b float64 }

var (
	green     = pdfColor{0.04, 0.48, 0.24}
	darkGreen = pdfColor{0.02, 0.34, 0.16}
	orange    = pdfColor{0.91, 0.39, 0.08}
	ink       = pdfColor{0.10, 0.12, 0.13}
	muted     = pdfColor{0.39, 0.42, 0.42}
	lineGray  = pdfColor{0.84, 0.86, 0.85}
	rowGray   = pdfColor{0.96, 0.97, 0.97}
	watermark = pdfColor{0.91, 0.95, 0.92}
)

type pdfCanvas struct{ stream strings.Builder }

func (p *pdfCanvas) text(font string, size, x, top float64, color pdfColor, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	fmt.Fprintf(&p.stream, "BT /%s %.2f Tf %.3f %.3f %.3f rg 1 0 0 1 %.2f %.2f Tm (%s) Tj ET\n",
		font, size, color.r, color.g, color.b, x, pageHeight-top, pdfEscape(value))
}

func (p *pdfCanvas) rightText(font string, size, right, top float64, color pdfColor, value string) {
	p.text(font, size, right-textWidth(value, size), top, color, value)
}

func (p *pdfCanvas) line(x1, top1, x2, top2, width float64, color pdfColor) {
	fmt.Fprintf(&p.stream, "q %.3f %.3f %.3f RG %.2f w %.2f %.2f m %.2f %.2f l S Q\n",
		color.r, color.g, color.b, width, x1, pageHeight-top1, x2, pageHeight-top2)
}

func (p *pdfCanvas) fillRect(x, top, width, height float64, color pdfColor) {
	fmt.Fprintf(&p.stream, "q %.3f %.3f %.3f rg %.2f %.2f %.2f %.2f re f Q\n",
		color.r, color.g, color.b, x, pageHeight-top-height, width, height)
}

func (p *pdfCanvas) strokeRect(x, top, width, height, lineWidth float64, color pdfColor) {
	fmt.Fprintf(&p.stream, "q %.3f %.3f %.3f RG %.2f w %.2f %.2f %.2f %.2f re S Q\n",
		color.r, color.g, color.b, lineWidth, x, pageHeight-top-height, width, height)
}

func (p *pdfCanvas) dashedLine(x1, top1, x2, top2, width float64, color pdfColor) {
	fmt.Fprintf(&p.stream, "q %.3f %.3f %.3f RG %.2f w [5 4] 0 d %.2f %.2f m %.2f %.2f l S Q\n",
		color.r, color.g, color.b, width, x1, pageHeight-top1, x2, pageHeight-top2)
}

func (p *pdfCanvas) watermark() {
	fmt.Fprintf(&p.stream, "q %.2f %.2f %.2f rg BT /F2 62 Tf 0.707 0.707 -0.707 0.707 168 278 Tm (ISPILO) Tj ET Q\n",
		watermark.r, watermark.g, watermark.b)
}

func (p *pdfCanvas) wrapped(font string, size, x, top, width, lineHeight float64, color pdfColor, value string, maxLines int) float64 {
	lines := wrapText(value, width, size, maxLines)
	for i, line := range lines {
		p.text(font, size, x, top+float64(i)*lineHeight, color, line)
	}
	return float64(len(lines)) * lineHeight
}

type quotationRenderer struct {
	q       *models.Quotation
	pages   []*pdfCanvas
	page    *pdfCanvas
	y       float64
	itemSeq int
}

func newQuotationRenderer(q *models.Quotation) *quotationRenderer {
	return &quotationRenderer{q: q}
}

func (r *quotationRenderer) render() {
	r.newPage(false)
	r.renderRecipientAndDetails()
	if strings.TrimSpace(r.q.Notes) != "" {
		r.renderProjectDescription(r.q.Notes)
	}
	r.renderItems()
	r.renderTotals()
	r.renderPayment()
	r.renderTerms()
	r.renderSignatures()
	if r.q.Topology != nil && len(r.q.Topology.Nodes) > 0 {
		r.renderTopology()
	}
}

func (r *quotationRenderer) newPage(continuation bool) {
	p := &pdfCanvas{}
	p.watermark()
	r.pages = append(r.pages, p)
	r.page = p
	r.renderHeader()
	if continuation {
		p.text("F2", 10, leftMargin, 139, orange, "ITEMS & SERVICES - CONTINUED")
		r.y = 155
		r.renderTableHeader()
	} else {
		r.y = 151
	}
	r.renderFooter(p, len(r.pages))
}

func (r *quotationRenderer) renderHeader() {
	company := strings.TrimSpace(r.q.CompanyName)
	if company == "" {
		company = "Service Provider"
	}
	r.page.text("F2", 22, leftMargin, 50, ink, truncate(company, 34))
	if r.q.BusinessType != "" {
		r.page.text("F1", 9, leftMargin, 68, muted, titleCase(r.q.BusinessType)+" services")
	}

	contactTop := 46.0
	for _, value := range nonEmpty(r.q.CompanyPhone, r.q.CompanyEmail, r.q.CompanyAddress) {
		r.page.rightText("F1", 9, rightEdge, contactTop, muted, truncate(value, 54))
		contactTop += 13
	}
	r.page.line(leftMargin, 104, rightEdge, 104, 2.2, green)
	r.page.text("F2", 8, leftMargin, 122, orange, "QUOTATION")
	r.page.rightText("F2", 8, rightEdge, 122, orange, "ISPILO DOCUMENT")
}

func (r *quotationRenderer) renderRecipientAndDetails() {
	created := r.q.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	r.page.text("F2", 8, leftMargin, r.y, orange, "QUOTATION TO")
	r.page.text("F2", 13, leftMargin, r.y+18, ink, truncate(r.q.CustomerName, 38))
	line := r.y + 34
	for _, value := range nonEmpty(maskCustomerPhoneIfNotAccepted(r.q.CustomerPhone, r.q.Status), r.q.CustomerEmail, r.q.CustomerLocation) {
		r.page.text("F1", 9.5, leftMargin, line, muted, truncate(value, 52))
		line += 13
	}

	r.page.rightText("F2", 8, rightEdge, r.y, orange, "QUOTATION DETAILS")
	r.page.rightText("F2", 15, rightEdge, r.y+19, green, truncate(r.q.QuotationNumber, 28))
	r.page.rightText("F2", 9.5, rightEdge, r.y+39, ink, "Date: "+created.Format("02 January 2006"))
	if r.q.ExpiresAt != nil {
		r.page.rightText("F2", 9.5, rightEdge, r.y+54, ink, "Valid until: "+r.q.ExpiresAt.Format("02 January 2006"))
	}
	r.y = math.Max(line, r.y+72) + 12
}

func (r *quotationRenderer) renderProjectDescription(value string) {
	lines := wrapText(value, 470, 9.5, 8)
	if len(lines) == 0 {
		return
	}
	height := 24 + float64(len(lines))*13
	if r.y+height > footerTop-10 {
		r.newPage(false)
	}
	r.page.text("F2", 8, leftMargin, r.y, orange, "PROJECT DESCRIPTION")
	r.page.fillRect(leftMargin, r.y+10, rightEdge-leftMargin, height-10, rowGray)
	r.page.fillRect(leftMargin, r.y+10, 2.5, height-10, green)
	for i, line := range lines {
		r.page.text("F1", 9.5, leftMargin+14, r.y+29+float64(i)*13, ink, line)
	}
	r.y += height + 15
}

func (r *quotationRenderer) renderItems() {
	if r.y+46 > footerTop {
		r.newPage(true)
	} else {
		r.page.text("F2", 8, leftMargin, r.y, orange, "ITEMS & SERVICES")
		r.y += 13
		r.renderTableHeader()
	}
	for _, item := range r.q.Items {
		if item == nil {
			continue
		}
		descriptionLines := wrapText(item.Description, 255, 8.4, 3)
		rowHeight := math.Max(39, 25+float64(len(descriptionLines))*11)
		if r.y+rowHeight > footerTop-8 {
			r.newPage(true)
		}
		r.itemSeq++
		if r.itemSeq%2 == 0 {
			r.page.fillRect(leftMargin, r.y, rightEdge-leftMargin, rowHeight, rowGray)
		}
		r.page.text("F1", 9, leftMargin+8, r.y+19, ink, strconv.Itoa(r.itemSeq))
		r.page.text("F2", 9.5, leftMargin+34, r.y+16, ink, truncate(item.Item, 46))
		for i, line := range descriptionLines {
			r.page.text("F1", 8.4, leftMargin+34, r.y+29+float64(i)*11, muted, line)
		}
		quantity := formatNumber(item.Quantity)
		if item.UnitSymbol != "" {
			quantity += " " + item.UnitSymbol
		}
		r.page.rightText("F1", 9, 391, r.y+21, ink, quantity)
		r.page.rightText("F1", 9, 474, r.y+21, ink, moneyText(item.UnitPrice))
		r.page.rightText("F2", 9.5, rightEdge-8, r.y+21, green, moneyText(item.Amount))
		r.page.line(leftMargin, r.y+rowHeight, rightEdge, r.y+rowHeight, 0.35, lineGray)
		r.y += rowHeight
	}
}

func (r *quotationRenderer) renderTableHeader() {
	r.page.fillRect(leftMargin, r.y, rightEdge-leftMargin, 25, green)
	r.page.text("F2", 8.5, leftMargin+8, r.y+16, pdfColor{1, 1, 1}, "#")
	r.page.text("F2", 8.5, leftMargin+34, r.y+16, pdfColor{1, 1, 1}, "ITEM / SERVICE")
	r.page.rightText("F2", 8.5, 391, r.y+16, pdfColor{1, 1, 1}, "QTY")
	r.page.rightText("F2", 8.5, 474, r.y+16, pdfColor{1, 1, 1}, "UNIT PRICE")
	r.page.rightText("F2", 8.5, rightEdge-8, r.y+16, pdfColor{1, 1, 1}, "TOTAL")
	r.y += 25
}

func (r *quotationRenderer) renderTotals() {
	rows := 2
	if r.q.DiscountAmount > 0 {
		rows++
	}
	if r.q.TransportEnabled && r.q.TransportAmount > 0 {
		rows++
	}
	if r.q.TaxEnabled {
		rows++
	}
	height := float64(rows)*16 + 38
	if r.y+height > footerTop-8 {
		r.newPage(false)
	}
	r.y += 10
	labelX := 360.0
	r.totalLine("Subtotal", r.q.Subtotal, labelX)
	if r.q.DiscountAmount > 0 {
		r.totalLine("Item discounts", -r.q.DiscountAmount, labelX)
	}
	if r.q.TransportEnabled && r.q.TransportAmount > 0 {
		r.totalLine("Transport", r.q.TransportAmount, labelX)
	}
	if r.q.TaxEnabled {
		r.totalLine(fmt.Sprintf("Tax %.2f%%", r.q.TaxRate), r.q.TaxAmount, labelX)
	}
	r.page.fillRect(342, r.y+4, rightEdge-342, 34, darkGreen)
	r.page.text("F2", 10, 354, r.y+25, pdfColor{1, 1, 1}, "TOTAL AMOUNT")
	r.page.rightText("F2", 15, rightEdge-10, r.y+25, pdfColor{1, 1, 1}, currencyLabel(r.q.Currency)+" "+moneyText(r.q.TotalAmount))
	r.y += 50
}

func (r *quotationRenderer) totalLine(label string, value float64, x float64) {
	r.page.text("F1", 8.5, x, r.y+11, muted, label)
	prefix := ""
	if value < 0 {
		prefix = "-"
		value = -value
	}
	r.page.rightText("F2", 9, rightEdge-8, r.y+11, ink, prefix+currencyLabel(r.q.Currency)+" "+moneyText(value))
	r.y += 16
}

func (r *quotationRenderer) renderPayment() {
	if strings.EqualFold(strings.TrimSpace(r.q.PaymentMethod), "NONE") || strings.TrimSpace(r.q.PaymentMethod) == "" {
		return
	}
	lines := []string{titleCase(r.q.PaymentMethod)}
	keys := make([]string, 0, len(r.q.PaymentDetails))
	for key := range r.q.PaymentDetails {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := r.q.PaymentDetails[key]
		if strings.TrimSpace(value) != "" {
			lines = append(lines, titleCase(strings.ReplaceAll(key, "_", " "))+": "+value)
		}
	}
	needed := 32 + float64(len(lines))*12
	if r.y+needed > footerTop-8 {
		r.newPage(false)
	}
	r.page.text("F2", 8, leftMargin, r.y, orange, "PAYMENT INFORMATION")
	r.y += 16
	for _, line := range lines {
		r.page.text("F1", 9, leftMargin, r.y, ink, truncate(line, 84))
		r.y += 12
	}
	r.y += 8
}

func (r *quotationRenderer) renderTerms() {
	if len(r.q.Terms) == 0 {
		return
	}
	if r.y+55 > footerTop-8 {
		r.newPage(false)
	}
	r.page.text("F2", 8, leftMargin, r.y, orange, "TERMS & CONDITIONS")
	r.y += 17
	for i, term := range r.q.Terms {
		lines := wrapText(fmt.Sprintf("%d. %s", i+1, term), rightEdge-leftMargin-12, 8.7, 4)
		needed := float64(len(lines))*12 + 3
		if r.y+needed > footerTop-8 {
			r.newPage(false)
			r.page.text("F2", 8, leftMargin, r.y, orange, "TERMS & CONDITIONS - CONTINUED")
			r.y += 17
		}
		for _, line := range lines {
			r.page.text("F1", 8.7, leftMargin+8, r.y, ink, line)
			r.y += 12
		}
		r.y += 3
	}
	r.y += 8
}

func (r *quotationRenderer) renderSignatures() {
	if r.y+68 > footerTop-8 {
		r.newPage(false)
	}
	r.page.text("F3", 9, leftMargin+78, r.y+5, muted, "Thank you for your business.")
	r.page.line(leftMargin, r.y+35, 228, r.y+35, 0.7, muted)
	r.page.line(384, r.y+35, rightEdge, r.y+35, 0.7, muted)
	r.page.text("F1", 8, leftMargin, r.y+49, muted, "Authorized by - "+truncate(r.q.CompanyName, 28))
	r.page.rightText("F1", 8, rightEdge, r.y+49, muted, "Client signature")
}

func (r *quotationRenderer) renderTopology() {
	topology := r.q.Topology
	r.newPage(false)
	r.page.text("F2", 8, leftMargin, 151, orange, "NETWORK DESIGN DIAGRAM")
	title := strings.TrimSpace(topology.Title)
	if title == "" {
		title = "Proposed Network Layout"
	}
	r.page.text("F2", 15, leftMargin, 173, ink, truncate(title, 52))
	r.page.text("F1", 9, leftMargin, 190, muted, truncate(joinWithDash(r.q.CustomerName, r.q.CustomerLocation), 78))
	r.page.rightText("F2", 8, rightEdge, 151, orange, "REFERENCE")
	r.page.rightText("F2", 13, rightEdge, 174, green, r.q.QuotationNumber)

	const canvasLeft = 67.0
	const canvasTop = 215.0
	const canvasWidth = 478.0
	const canvasHeight = 405.0
	r.page.fillRect(canvasLeft, canvasTop, canvasWidth, canvasHeight, pdfColor{0.985, 0.99, 0.985})
	r.page.strokeRect(canvasLeft, canvasTop, canvasWidth, canvasHeight, 0.6, lineGray)

	type point struct{ x, y float64 }
	points := make(map[string]point, len(topology.Nodes))
	for _, node := range topology.Nodes {
		if node == nil {
			continue
		}
		points[node.ID] = point{
			x: canvasLeft + 48 + node.X*(canvasWidth-96),
			y: canvasTop + 38 + node.Y*(canvasHeight-76),
		}
	}
	for _, link := range topology.Links {
		if link == nil {
			continue
		}
		from, fromOK := points[link.From]
		to, toOK := points[link.To]
		if !fromOK || !toOK {
			continue
		}
		if link.Type == "ethernet" {
			r.page.line(from.x, from.y, to.x, to.y, 1.4, pdfColor{0.10, 0.38, 0.76})
		} else {
			r.page.dashedLine(from.x, from.y, to.x, to.y, 1.4, green)
		}
	}
	for _, node := range topology.Nodes {
		if node == nil {
			continue
		}
		position, ok := points[node.ID]
		if !ok {
			continue
		}
		x, top := position.x-39, position.y-20
		r.page.fillRect(x, top, 78, 40, pdfColor{1, 1, 1})
		r.page.strokeRect(x, top, 78, 40, 1, green)
		r.page.text("F2", 7.6, x+7, top+16, ink, truncate(node.Label, 17))
		r.page.text("F1", 6.4, x+7, top+29, muted, topologyTypeLabel(node.Type))
	}

	r.page.line(198, 650, 230, 650, 1.5, pdfColor{0.10, 0.38, 0.76})
	r.page.text("F1", 8, 238, 653, muted, "Ethernet cable")
	r.page.dashedLine(350, 650, 382, 650, 1.5, green)
	r.page.text("F1", 8, 390, 653, muted, "Wireless link")
}

func (r *quotationRenderer) renderFooter(p *pdfCanvas, page int) {
	p.line(leftMargin, footerTop, rightEdge, footerTop, 0.5, lineGray)
	// Vector check mark. It is branding only, not verification of the issuer's claims.
	p.line(leftMargin, 720, leftMargin+4, 724, 1.7, green)
	p.line(leftMargin+4, 724, leftMargin+11, 715, 1.7, green)
	p.text("F2", 9, leftMargin+16, 722, green, "Ispilo")
	p.text("F1", 7.2, leftMargin+55, 722, muted, "generated document")
	if r.q.PublicCode != "" {
		p.rightText("F1", 7.2, rightEdge, 722, muted, "Reference: "+r.q.PublicCode)
	}
	disclaimer := "CAUTION: This quotation is issued and owned by " + fallback(r.q.CompanyName, "the issuing provider") + ". The issuer is solely responsible for its prices, terms, taxes, goods, services and fulfilment. Ispilo only provides document-generation and sharing tools; it does not guarantee or assume liability for this quotation. Verify all details before payment."
	p.wrapped("F1", 6.3, leftMargin, 741, rightEdge-leftMargin-28, 8.2, muted, disclaimer, 3)
	p.rightText("F1", 6.3, rightEdge, 765, muted, fmt.Sprintf("Page %d", page))
}

func (r *quotationRenderer) pdf() []byte {
	pageCount := len(r.pages)
	fontRegular := 3 + pageCount
	fontBold := fontRegular + 1
	fontItalic := fontRegular + 2
	firstContent := fontRegular + 3
	objects := make([]string, 0, 2+pageCount*2+3)
	objects = append(objects, "<< /Type /Catalog /Pages 2 0 R >>")
	kids := make([]string, pageCount)
	for i := range r.pages {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i)
	}
	objects = append(objects, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pageCount))
	for i := range r.pages {
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R /F3 %d 0 R >> >> /Contents %d 0 R >>", fontRegular, fontBold, fontItalic, firstContent+i))
	}
	objects = append(objects,
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Oblique >>",
	)
	for _, page := range r.pages {
		content := page.stream.String()
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	}
	return buildPDF(objects)
}

func buildPDF(objects []string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for i, object := range objects {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i := 1; i < len(offsets); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

func wrapText(value string, width, size float64, maxLines int) []string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if value == "" || width <= 0 || size <= 0 {
		return nil
	}
	maxChars := int(width / (size * 0.51))
	if maxChars < 8 {
		maxChars = 8
	}
	words := strings.Fields(value)
	lines := make([]string, 0, 4)
	current := ""
	for _, word := range words {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if len([]rune(candidate)) <= maxChars {
			current = candidate
			continue
		}
		if current != "" {
			lines = append(lines, current)
		}
		current = truncate(word, maxChars)
		if maxLines > 0 && len(lines) == maxLines {
			break
		}
	}
	if current != "" && (maxLines <= 0 || len(lines) < maxLines) {
		lines = append(lines, current)
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	if maxLines > 0 && len(lines) == maxLines && strings.Join(lines, " ") != value {
		lines[len(lines)-1] = truncate(lines[len(lines)-1], maxChars-3) + "..."
	}
	return lines
}

func textWidth(value string, size float64) float64 {
	return float64(len([]rune(value))) * size * 0.50
}

func pdfEscape(value string) string {
	value = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r > unicode.MaxASCII || (!unicode.IsPrint(r) && r != ' ') {
			return '?'
		}
		return r
	}, value)
	return strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)").Replace(value)
}

func truncate(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) <= max {
		return string(runes)
	}
	if max <= 3 {
		return string(runes[:max])
	}
	return string(runes[:max-3]) + "..."
}

func moneyText(value float64) string {
	negative := value < 0
	if negative {
		value = -value
	}
	raw := fmt.Sprintf("%.2f", value)
	parts := strings.Split(raw, ".")
	integer := parts[0]
	for i := len(integer) - 3; i > 0; i -= 3 {
		integer = integer[:i] + "," + integer[i:]
	}
	decimal := "." + parts[1]
	if parts[1] == "00" {
		decimal = ""
	}
	if negative {
		return "-" + integer + decimal
	}
	return integer + decimal
}

func formatNumber(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

func currencyLabel(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "KES") {
		return "KSh"
	}
	if strings.TrimSpace(value) == "" {
		return "KSh"
	}
	return strings.ToUpper(strings.TrimSpace(value))
}

func titleCase(value string) string {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(value)))
	for i, word := range words {
		if word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(words, " ")
}

func fallback(value, otherwise string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return otherwise
}

func joinWithDash(values ...string) string {
	return strings.Join(nonEmpty(values...), " - ")
}

func topologyTypeLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "access_point":
		return "Access point"
	case "radio":
		return "Wireless radio"
	case "client":
		return "Client / users"
	case "internet":
		return "Internet uplink"
	default:
		return titleCase(strings.ReplaceAll(value, "_", " "))
	}
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func maskCustomerPhoneIfNotAccepted(phone, status string) string {
	if strings.TrimSpace(phone) == "" {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(status), "ACCEPTED") {
		return phone
	}
	return utils.MaskPhone(phone)
}
