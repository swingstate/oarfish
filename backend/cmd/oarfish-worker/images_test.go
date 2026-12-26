package main

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestImagesAndRemoval(t *testing.T) {
	used, free := strings.Repeat("a", 64), strings.Repeat("b", 64)
	container := strings.Repeat("c", 64)
	var removed []string
	h := packageHost{answers: nil}
	h.run = func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		switch args[0] {
		case "images":
			return []byte(`[{"Id":"` + used + `","Names":["docker.io/library/web:latest"],"Size":2048000},{"Id":"` + free + `","Names":["docker.io/library/old@sha256:` + free + `"],"Size":1024}]`), 0, nil
		case "ps":
			return []byte(`[{"Id":"` + container + `","Names":["web"],"Image":"web","ImageID":"` + used + `","State":"running"}]`), 0, nil
		}
		removed = append(removed, strings.Join(args, " "))
		return nil, 0, nil
	}
	rows, refusal := h.listImages(context.Background())
	if refusal != refusalNone || len(rows) != 2 || !slices.Equal(rows[0].Used, []string{container}) || rows[0].SizeKiB != 2000 || rows[1].Name != "docker.io/library/old" {
		t.Fatalf("list: %q %+v", refusal, rows)
	}
	if got := h.removeImage(context.Background(), used); got != "host_changed" || removed != nil {
		t.Fatalf("an image in use: %q %v", got, removed)
	}
	if got := h.removeImage(context.Background(), strings.Repeat("d", 64)); got != refusalContainerGone {
		t.Fatalf("an unknown image: %q", got)
	}
	if got := h.removeImage(context.Background(), free); got != refusalNone || !slices.Equal(removed, []string{"image rm -- " + free}) {
		t.Fatalf("a free image: %q %v", got, removed)
	}
}
