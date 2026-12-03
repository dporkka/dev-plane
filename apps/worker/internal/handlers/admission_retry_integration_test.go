package handlers

import (
	"errors"
	"github.com/nats-io/nats.go"
	"log/slog"
	"net"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

func TestAdmissionFailureRedelivered(t *testing.T) {
	bin, err := exec.LookPath("nats-server")
	if err != nil {
		t.Skip("isolated nats-server binary unavailable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	proc := exec.Command(bin, "-js", "-a", "127.0.0.1", "-p", strconv.Itoa(port), "-sd", t.TempDir())
	if err = proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = proc.Process.Kill(); _ = proc.Wait() }()
	var nc *nats.Conn
	for i := 0; i < 100; i++ {
		nc, err = nats.Connect("nats://127.0.0.1:"+strconv.Itoa(port), nats.Timeout(100*time.Millisecond), nats.NoReconnect())
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := nc.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = js.AddStream(&nats.StreamConfig{Name: "RUNS", Subjects: []string{"runs.triggered"}, Storage: nats.MemoryStorage}); err != nil {
		t.Fatal(err)
	}
	admissionErr := errors.New("temporary host probe failure")
	executor := &fakeRunExecutor{}
	handler := NewRunHandler(nil, slog.Default(), nil).WithRunExecutor(executor).WithRunAdmission(&fakeRunAdmission{err: admissionErr})
	seen := make(chan uint64, 4)
	errs := make(chan error, 4)
	sub, err := js.Subscribe("runs.triggered", func(msg *nats.Msg) {
		m, e := msg.Metadata()
		if e != nil {
			errs <- e
			return
		}
		e = handler.HandleRunTriggered(msg)
		errs <- e
		seen <- m.NumDelivered
	}, nats.Durable("retry-proof"), nats.AckWait(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()
	if _, err = js.Publish("runs.triggered", []byte(`{"run_id":"run-1","task_id":"task-1"}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []uint64{1, 2} {
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("delivery %d want %d", got, want)
			}
			if e := <-errs; !errors.Is(e, admissionErr) {
				t.Fatalf("error %v", e)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("admission failure was not redelivered")
		}
	}
	if executor.runID != "" {
		t.Fatal("admission failure executed run")
	}
}
