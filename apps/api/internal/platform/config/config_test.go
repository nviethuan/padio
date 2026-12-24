package config

import (
	"flag"
	"os"
	"testing"
	"time"
)

func withArgs(t *testing.T, args []string) Config {
	t.Helper()
	oldArgs, oldFlag := os.Args, flag.CommandLine
	t.Cleanup(func() {
		os.Args, flag.CommandLine = oldArgs, oldFlag
	})
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	os.Args = append([]string{"server"}, args...)
	return Parse()
}

func TestParseDefaults(t *testing.T) {
	cfg := withArgs(t, nil)
	if cfg.Addr != ":8080" || cfg.MusicDir != "./music" || cfg.Shuffle ||
		cfg.Prebuffer != 0 || cfg.YTDLP != "yt-dlp" || cfg.MaxMinutes != 15 ||
		cfg.MinFreeBytes != uint64(300)<<20 || cfg.Token != "" ||
		cfg.EnvFile != ".env" || cfg.CORSOrigin != "" {
		t.Fatalf("default cfg = %+v", cfg)
	}
}

func TestParseFlags(t *testing.T) {
	cfg := withArgs(t, []string{
		"-addr", ":9090",
		"-dir", "/music",
		"-shuffle",
		"-prebuffer", "1s",
		"-ytdlp", "/bin/yt-dlp",
		"-maxmin", "30",
		"-minfree", "0",
		"-token", "tok",
		"-env", "/tmp/.env",
		"-cors", "http://localhost:3000",
	})
	if cfg.Addr != ":9090" || cfg.MusicDir != "/music" || !cfg.Shuffle ||
		cfg.Prebuffer != time.Second || cfg.YTDLP != "/bin/yt-dlp" ||
		cfg.MaxMinutes != 30 || cfg.MinFreeBytes != 0 || cfg.Token != "tok" ||
		cfg.EnvFile != "/tmp/.env" || cfg.CORSOrigin != "http://localhost:3000" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestParseMinFreeNegative(t *testing.T) {
	cfg := withArgs(t, []string{"-minfree=-5"})
	if cfg.MinFreeBytes != 0 {
		t.Fatalf("MinFreeBytes = %d, want 0", cfg.MinFreeBytes)
	}
}
