package app

import (
	"bytes"
	"context"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/handler"
	"ldrop/server"
	"ldrop/service"
	"ldrop/utils"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
)

func TestIntegration_TransferOverQUIC(t *testing.T) {
	senderDir := t.TempDir()
	filePayload := bytes.Repeat([]byte("X"), 200*1024)
	filePath := filepath.Join(senderDir, "sample.bin")
	if err := os.WriteFile(filePath, filePayload, 0o644); err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(senderDir, "pkg")
	if err := os.MkdirAll(filepath.Join(dirPath, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirPath, "root.txt"), []byte("root"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirPath, "sub", "nested.txt"), []byte("nested"), 0o644); err != nil {
		t.Fatal(err)
	}

	sess := &dto.ShareSession{
		SessionID: "integration-sid",
		Name:      "batch",
		Items: []*dto.ShareItem{
			{ItemID: "file-i", Name: "sample.bin", Type: dto.ItemFile, Size: int64(len(filePayload)), Path: filePath},
			{ItemID: "dir-i", Name: "pkg", Type: dto.ItemDir, Size: -1, Path: dirPath},
		},
	}

	senderFS := service.NewFileService(senderDir)
	senderFS.Share(sess)

	peer := utils.NewPeer()
	fileH := handler.NewFileHandler(senderFS)
	peerH := handler.NewPeerHandler(peer)

	listener, err := server.NewListener(0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Shutdown()

	httpSrv := server.NewHTTP(peerH, fileH)
	serverErr := make(chan error, 1)
	go func() { serverErr <- httpSrv.Start(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpSrv.Close(ctx)
	})

	recvDir := t.TempDir()
	recvFS := service.NewFileService(recvDir)
	recvTLS, err := utils.GenerateSelfSignedTLS()
	if err != nil {
		t.Fatalf("recv tls: %v", err)
	}
	c := client.NewHTTP("test-receiver", &recvTLS.Certificates[0])

	entry := &mdns.ServiceEntry{
		Name:   "sender._ldrop._udp.local.",
		Host:   "localhost.",
		AddrV4: net.IPv4(127, 0, 0, 1),
		Port:   listener.GetPort(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := c.Ack(ctx, entry); err != nil {
		t.Fatalf("Ack: %v", err)
	}

	got, err := c.Manifest(ctx, entry, sess.SessionID)
	if err != nil {
		t.Fatalf("Manifest: %v", err)
	}
	if got.SessionID != sess.SessionID || len(got.Items) != 2 {
		t.Fatalf("Manifest returned %+v", got)
	}

	body, err := c.Download(ctx, entry, sess.SessionID, "file-i", 0)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if err := recvFS.Save("sample.bin", body); err != nil {
		body.Close()
		t.Fatal(err)
	}
	body.Close()

	saved, err := os.ReadFile(filepath.Join(recvDir, "sample.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, filePayload) {
		t.Errorf("file mismatch: got %d bytes, want %d", len(saved), len(filePayload))
	}

	arcBody, err := c.DownloadArchive(ctx, entry, sess.SessionID, "dir-i")
	if err != nil {
		t.Fatalf("DownloadArchive: %v", err)
	}
	if err := recvFS.ExtractDirArchive("pkg", arcBody); err != nil {
		arcBody.Close()
		t.Fatalf("ExtractDirArchive: %v", err)
	}
	arcBody.Close()

	rootContent, err := os.ReadFile(filepath.Join(recvDir, "pkg", "root.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rootContent) != "root" {
		t.Errorf("root.txt = %q", rootContent)
	}
	nested, err := os.ReadFile(filepath.Join(recvDir, "pkg", "sub", "nested.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(nested) != "nested" {
		t.Errorf("nested.txt = %q", nested)
	}

	if err := c.Done(ctx, entry); err != nil {
		t.Fatalf("Done: %v", err)
	}

	select {
	case <-peer.Started():
	default:
		t.Error("peer.Started() not fired")
	}
	waitDone := make(chan struct{})
	go func() { peer.WaitAll(); close(waitDone) }()
	select {
	case <-waitDone:
	case <-time.After(2 * time.Second):
		t.Error("peer.WaitAll did not return")
	}
}
