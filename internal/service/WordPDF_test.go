package service

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"
)

func TestWordPDFLocal(t *testing.T) {
	path := os.Getenv("BRM_TEST_DOCX")
	if path == "" {
		t.Skip("set BRM_TEST_DOCX for LibreOffice integration")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckWordTemplate(data); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	pdf, err := WordPDF(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("cold", time.Since(start), "bytes", len(pdf))
	start = time.Now()
	next, err := WordPDF(context.Background(), data)
	if err != nil || !bytes.Equal(pdf, next) || &pdf[0] != &next[0] {
		t.Fatal("cache miss", err)
	}
	t.Log("cached", time.Since(start))
	if out := os.Getenv("BRM_TEST_PDF"); out != "" {
		f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.Write(pdf); err != nil {
			t.Fatal(err)
		}
	}
}
