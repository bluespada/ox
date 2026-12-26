package transport

import "testing"

func TestShouldPreferURLWhenImageHasURL(t *testing.T) {
	img := Image{URL: "https://example.com/a.png", Data: "AAAA", MediaType: "image/jpeg"}
	if got := img.SourceURL(); got != "https://example.com/a.png" {
		t.Fatalf("SourceURL() = %q, want the URL", got)
	}
}

func TestShouldBuildDataURLFromDataWhenNoURL(t *testing.T) {
	img := Image{Data: "AAAA", MediaType: "image/jpeg"}
	if got := img.SourceURL(); got != "data:image/jpeg;base64,AAAA" {
		t.Fatalf("SourceURL() = %q, want a data URL with the media type", got)
	}
}

func TestShouldDefaultDataURLMediaTypeToPNG(t *testing.T) {
	img := Image{Data: "AAAA"}
	if got := img.SourceURL(); got != "data:image/png;base64,AAAA" {
		t.Fatalf("SourceURL() = %q, want the image/png data URL", got)
	}
}

func TestShouldReturnEmptySourceURLWhenImageIsEmpty(t *testing.T) {
	if got := (Image{}).SourceURL(); got != "" {
		t.Fatalf("SourceURL() = %q, want empty", got)
	}
}
