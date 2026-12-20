package remote

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func BenchmarkAttachmentBinaryUploadBoundary(b *testing.B) {
	core, _ := openStoredHost(b, b.TempDir())
	devices, token := testPairedDevices(b, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		b.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), contracts.MaxAttachmentBytes)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		request := httptest.NewRequest(http.MethodPost, "/v1/attachments?name=limit.bin", bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/octet-stream")
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		b.StopTimer()
		items, err := decodeResponse[[]contracts.Attachment](response.Result(), 64<<10)
		if response.Code != http.StatusOK || err != nil || len(items) != 1 || items[0].Size != int64(len(payload)) {
			b.Fatal("binary upload failed", err)
		}
		if err := core.ReleaseAttachment(b.Context(), contracts.ReleaseAttachment{ID: items[0].ID}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
