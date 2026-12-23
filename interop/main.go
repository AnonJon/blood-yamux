// Runs the Blood yamux packages against HashiCorp's, each as client and as server.
//
//	go run . PATH_TO_BLOOD_BINARY
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

func main() {
	log.SetFlags(0)
	time.AfterFunc(60*time.Second, func() { log.Fatal("timed out") })
	for _, mode := range []string{"dial", "tcp-dial", "tcp-idle"} {
		if err := bloodClient(os.Args[1], mode); err != nil {
			log.Fatal("blood ", mode, ", go server: ", err)
		}
	}
	for _, mode := range []string{"serve", "tcp-serve"} {
		if err := bloodServer(os.Args[1], mode); err != nil {
			log.Fatal("go client, blood ", mode, ": ", err)
		}
	}
	fmt.Println("ok")
}

func config() *yamux.Config {
	c := yamux.DefaultConfig()
	// Often enough to cross the data.
	c.KeepAliveInterval = 5 * time.Millisecond
	c.LogOutput = os.Stderr
	return c
}

func bloodClient(blood, mode string) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go func() {
		conn, err := l.Accept()
		if err != nil {
			log.Fatal(err)
		}
		c := config()
		c.MaxStreamWindowSize = 500000
		s, err := yamux.Server(conn, c)
		if err != nil {
			log.Fatal(err)
		}
		for {
			st, err := s.AcceptStream()
			if err != nil {
				return
			}
			go func() {
				io.Copy(st, st)
				st.Close()
			}()
		}
	}()
	return run(exec.Command(blood, mode, fmt.Sprint(l.Addr().(*net.TCPAddr).Port)))
}

func bloodServer(blood, mode string) error {
	cmd := exec.Command(blood, mode)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r := bufio.NewReader(out)
	port, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	conn, err := net.Dial("tcp", "127.0.0.1:"+strings.TrimSpace(port))
	if err != nil {
		return err
	}
	s, err := yamux.Client(conn, config())
	if err != nil {
		return err
	}
	if _, err := s.Ping(); err != nil {
		return fmt.Errorf("ping: %w", err)
	}

	st, err := s.OpenStream()
	if err != nil {
		return err
	}
	if _, err := st.Write([]byte("reset me")); err != nil {
		return err
	}
	if _, err := st.Read(make([]byte, 1)); !errors.Is(err, yamux.ErrConnectionReset) {
		return fmt.Errorf("wanted a reset, got %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- echo(s, i)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return err
		}
	}
	if err := s.GoAway(); err != nil {
		return err
	}
	conn.Close()
	rest, _ := io.ReadAll(r)
	fmt.Print(string(rest))
	return cmd.Wait()
}

func echo(s *yamux.Session, seed int) error {
	rng := rand.New(rand.NewSource(int64(seed)))
	want := make([]byte, rng.Intn([]int{1, 5000, 400000, 1500000}[seed%4]))
	rng.Read(want)
	st, err := s.OpenStream()
	if err != nil {
		return err
	}
	go func() {
		for rest := want; len(rest) > 0; {
			n := min(len(rest), 1+rng.Intn(100000))
			if _, err := st.Write(rest[:n]); err != nil {
				return
			}
			rest = rest[n:]
		}
		st.Close()
	}()
	got, err := io.ReadAll(st)
	if err != nil {
		return fmt.Errorf("stream %d: %w", seed, err)
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("stream %d: got %d bytes back of %d, or wrong ones", seed, len(got), len(want))
	}
	return nil
}

func run(cmd *exec.Cmd) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
