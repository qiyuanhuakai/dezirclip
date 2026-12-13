package ocr

import (
	"context"
	"testing"

	"github.com/qiyuanhuakai/dezirclip/clients/go/protocol"
)

func TestOCRPreviewCancelsOnCollapseAndRejectsAnotherRow(t *testing.T) {
	var controller Controller
	source := Source{ID: 42, Timestamp: 20, Host: "local", Epoch: 5, Protected: true}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request := make(chan protocol.ManualOcrParams, 1)
	finish := make(chan func() bool, 1)
	read := func(_ context.Context, params protocol.ManualOcrParams) (protocol.ManualOcrText, error) {
		request <- params
		text := "fixture"
		return protocol.ManualOcrText{Status: "done", Text: &text}, nil
	}
	post := func(apply func() bool) { finish <- apply }
	if controller.Preview(source).Expanded || controller.Status(source, "done") != "done" || len(request) != 0 {
		t.Fatal("collapsed metadata requested text")
	}
	if !controller.Open(ctx, source, read, post) || controller.Open(ctx, source, read, post) {
		t.Fatal("duplicate preview request was started")
	}
	if got := <-request; got != source.params() {
		t.Fatalf("preview lost its authorization: %+v", got)
	}
	controller.ClosePreview()
	if (<-finish)() || controller.Preview(source) != (Preview{}) {
		t.Fatal("late result survived collapse")
	}

	controller.Open(ctx, source, read, post)
	<-request
	if !(<-finish)() || controller.Preview(source).Text != "fixture" {
		t.Fatal("bound result did not appear on expansion")
	}
	other := source
	other.Timestamp++
	if controller.Preview(other).Expanded {
		t.Fatal("new image revision inherited old text")
	}
	cancel()
	if controller.Preview(source) != (Preview{}) {
		t.Fatal("revoked reveal retained text")
	}
}

func TestOCRRecognizeAndCopyUseHostWithoutAnOpenPreview(t *testing.T) {
	var controller Controller
	source := Source{ID: 3, Host: "local", Epoch: 4}
	ctx := context.Background()
	requests := make(chan protocol.ManualOcrParams, 2)
	finish := make(chan func() bool, 2)
	write := func(_ context.Context, params protocol.ManualOcrParams) error {
		requests <- params
		return ErrUnsupported
	}
	post := func(apply func() bool) { finish <- apply }
	if !controller.Recognize(ctx, source, write, post) || controller.Recognize(ctx, source, write, post) ||
		controller.Status(source, "done") != "processing" {
		t.Fatal("recognition did not take one pending slot")
	}
	if got := <-requests; got != source.params() || !(<-finish)() {
		t.Fatalf("recognition lost its source: %+v", got)
	}
	if controller.Status(source, "") != "unsupported" ||
		!controller.EntryChanged(source.ID, false) || controller.Status(source, "done") != "done" {
		t.Fatal("record update did not retire old recognition feedback")
	}
	copyPost := func(apply func() bool, _ error) { post(apply) }
	if !controller.Copy(ctx, source, write, copyPost) || controller.Copy(ctx, source, write, copyPost) {
		t.Fatal("collapsed copy was blocked or allowed twice")
	}
	if got := <-requests; got != source.params() {
		t.Fatalf("copy lost its source: %+v", got)
	}
	controller.Reset()
	if (<-finish)() || controller.Preview(source).Expanded {
		t.Fatal("a retired copy updated the next presentation")
	}
}

func TestSessionImageOCRBindsNegativeIDToHost(t *testing.T) {
	src := Source{ID: -42, Host: "original", Epoch: 7}
	if !eligible(context.Background(), src) || src.params().Id != -42 || src.params().ServiceInstanceId != "original" {
		t.Fatal("session image did not retain its Host identity")
	}
	if eligible(context.Background(), Source{ID: -42}) || eligible(context.Background(), Source{Host: "original"}) {
		t.Fatal("accepted an unbound session image")
	}
}
