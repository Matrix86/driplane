package filters

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Matrix86/driplane/data"
)

func TestNewPDFFilter(t *testing.T) {
	filter, err := NewPDFFilter(map[string]string{
		"filename": "/tmp/{{.main}}",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f, ok := filter.(*PDF)
	if !ok {
		t.Fatal("cannot cast to *PDF")
	}
	if f.filename == nil {
		t.Errorf("expected filename template to be set")
	}
}

func TestNewPDFFilterWithTarget(t *testing.T) {
	filter, err := NewPDFFilter(map[string]string{
		"target": "body",
	})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*PDF)
	if f.target != "body" {
		t.Errorf("expected target 'body', got '%s'", f.target)
	}
	if f.filename != nil {
		t.Errorf("expected filename to be nil when target is set")
	}
}

func TestNewPDFFilterDefaults(t *testing.T) {
	filter, err := NewPDFFilter(map[string]string{})
	if err != nil {
		t.Fatalf("constructor returned error: %s", err)
	}

	f := filter.(*PDF)
	if f.target != "main" {
		t.Errorf("default target should be 'main', got '%s'", f.target)
	}
}

func TestNewPDFFilterInvalidTemplate(t *testing.T) {
	_, err := NewPDFFilter(map[string]string{
		"filename": "{{.invalid",
	})
	if err == nil {
		t.Errorf("expected error for invalid filename template")
	}
}

func TestPDFDoFilterNonexistentFile(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{
		"filename": "/tmp/nonexistent_pdf_99999.pdf",
	})
	f := filter.(*PDF)

	msg := data.NewMessage("test")
	_, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for nonexistent PDF file")
	}
}

func TestPDFDoFilterWithBytesUnsupported(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{})
	f := filter.(*PDF)

	// non-[]byte message should fail
	msg := data.NewMessage("not bytes")
	ok, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for non-[]byte data")
	}
	if ok {
		t.Errorf("DoFilter should return false for unsupported type")
	}
}

func TestPDFDoFilterWithInvalidPDFBytes(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{})
	f := filter.(*PDF)

	// Invalid data that is []byte but not a valid PDF
	msg := data.NewMessage([]byte("not a valid pdf content"))
	_, err := f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for invalid PDF bytes")
	}
}

func TestPDFDoFilterWithFilenameInvalidPDF(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "pdf_test_*.pdf")
	if err != nil {
		t.Fatalf("cannot create temp file: %s", err)
	}
	tmpFile.WriteString("not a valid pdf")
	tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	filter, _ := NewPDFFilter(map[string]string{
		"filename": tmpFile.Name(),
	})
	f := filter.(*PDF)

	msg := data.NewMessage("test")
	_, err = f.DoFilter(msg)
	if err == nil {
		t.Errorf("expected error for invalid PDF file")
	}
}

func TestPDFOnEvent(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{})
	f := filter.(*PDF)
	f.OnEvent(&data.Event{})
}

func TestPDFFilterSprigFunctions(t *testing.T) {
	filter, err := NewPDFFilter(map[string]string{
		"filename": "/tmp/{{ .main | lower }}.pdf",
	})
	if err != nil {
		t.Fatalf("constructor should accept sprig functions: %s", err)
	}
	f := filter.(*PDF)
	if f.filename == nil {
		t.Fatal("filename template should be set")
	}

	msg := data.NewMessage("TESTFILE")
	result, err := msg.ApplyPlaceholder(f.filename)
	if err != nil {
		t.Fatalf("ApplyPlaceholder returned error: %s", err)
	}
	if result != "/tmp/testfile.pdf" {
		t.Errorf("expected '/tmp/testfile.pdf', got '%s'", result)
	}
}

func TestPDFFilterRegistered(t *testing.T) {
	if _, ok := filterFactories["pdffilter"]; !ok {
		t.Errorf("pdf filter should be registered as 'pdffilter'")
	}
}

// xtMinimalPDF builds a tiny single-page PDF showing text with Helvetica,
// with a correct xref table.
func xtMinimalPDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func TestPDFDoFilterExtractsTextFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(path, xtMinimalPDF("Hello Driplane"), 0600); err != nil {
		t.Fatal(err)
	}
	filter, err := NewPDFFilter(map[string]string{"filename": dir + "/{{ .main }}"})
	if err != nil {
		t.Fatal(err)
	}
	msg := data.NewMessage("doc.pdf")
	ok, err := filter.(*PDF).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	if !strings.Contains(msg.GetMessage().(string), "Hello Driplane") {
		t.Fatalf("extracted text: %q", msg.GetMessage())
	}
	// NOTE: in filename mode "fulltext" holds the rendered file path.
	if msg.GetExtra()["fulltext"] != path {
		t.Fatalf("fulltext: %v", msg.GetExtra()["fulltext"])
	}
}

func TestPDFDoFilterExtractsTextFromBytes(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{"target": "body"})
	msg := data.NewMessageWithExtra("orig", map[string]interface{}{"body": xtMinimalPDF("From Bytes")})
	ok, err := filter.(*PDF).DoFilter(msg)
	if !ok || err != nil {
		t.Fatalf("DoFilter: %v %v", ok, err)
	}
	if !strings.Contains(msg.GetMessage().(string), "From Bytes") {
		t.Fatalf("extracted text: %q", msg.GetMessage())
	}
	// "fulltext" is read from main after it was overwritten: it equals the text.
	if msg.GetExtra()["fulltext"] != msg.GetMessage() {
		t.Fatalf("fulltext: %v", msg.GetExtra()["fulltext"])
	}
}

func TestPDFDoFilterFilenameRenderError(t *testing.T) {
	filter, _ := NewPDFFilter(map[string]string{"filename": `{{ fail "boom" }}`})
	ok, err := filter.(*PDF).DoFilter(data.NewMessage("x"))
	if ok || err == nil {
		t.Fatalf("expected render error, got (%v,%v)", ok, err)
	}
}
