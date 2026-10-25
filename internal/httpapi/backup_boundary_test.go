package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"auto-check-in/internal/domain"
)

func TestRestoreAcceptsMaximumArchiveAfterBase64Encoding(t *testing.T) {
	server, service := testAPI(t)
	const password = "boundary-fixture-password"
	archive, err := service.Export(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	// Trailing JSON whitespace is legal and keeps the authenticated backup intact.
	archive = append(archive, bytes.Repeat([]byte{' '}, domain.MaxBackupArchiveBytes-len(archive))...)
	body, err := json.Marshal(struct {
		Password string `json:"password"`
		Archive  []byte `json:"archive"`
	}{password, archive})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 64<<20 {
		t.Fatal("fixture does not exercise the former encoded body limit")
	}
	request, _ := http.NewRequest("POST", server.URL+"/api/v1/backup/restore", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer test-private-token")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("maximum legal archive failed: %d %s", response.StatusCode, data)
	}
}
