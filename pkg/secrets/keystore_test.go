package secrets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	osexec "os/exec"
	"strings"
	"testing"

	execRunner "github.com/alexgorbatchev/dotfiles/pkg/exec"
)

func TestKeyStoreSelection(t *testing.T) {
	runner := execRunner.NewMockRunner()

	macStore := NewDefaultKeyStore(KeyStoreOptions{
		GOOS:         "darwin",
		Runner:       runner,
		GeneratedDir: "/home/user/.dotfiles/.generated",
	})
	if macStore.Name() != "macos-keychain" {
		t.Errorf("darwin keystore = %q, want macos-keychain", macStore.Name())
	}

	linuxDesktop := NewDefaultKeyStore(KeyStoreOptions{
		GOOS:         "linux",
		Runner:       runner,
		LookPath:     func(string) (string, error) { return "/usr/bin/secret-tool", nil },
		Getenv:       func(k string) string { return "unix:path=/run/user/1000/bus" },
		GeneratedDir: "/home/user/.dotfiles/.generated",
	})
	if linuxDesktop.Name() != "secret-tool+linux-keyctl" {
		t.Errorf("linux desktop keystore = %q, want secret-tool+linux-keyctl", linuxDesktop.Name())
	}

	linuxHeadlessWithTool := NewDefaultKeyStore(KeyStoreOptions{
		GOOS:         "linux",
		Runner:       runner,
		LookPath:     func(string) (string, error) { return "/usr/bin/secret-tool", nil },
		Getenv:       func(string) string { return "" },
		GeneratedDir: "/home/user/.dotfiles/.generated",
	})
	if linuxHeadlessWithTool.Name() != "secret-tool+linux-keyctl" {
		t.Errorf("linux with secret-tool binary = %q, want secret-tool+linux-keyctl", linuxHeadlessWithTool.Name())
	}

	linuxHeadless := NewDefaultKeyStore(KeyStoreOptions{
		GOOS:         "linux",
		Runner:       runner,
		LookPath:     func(string) (string, error) { return "", osexec.ErrNotFound },
		Getenv:       func(string) string { return "" },
		GeneratedDir: "/home/user/.dotfiles/.generated",
	})
	if linuxHeadless.Name() != "linux-keyctl" {
		t.Errorf("linux headless keystore = %q, want linux-keyctl", linuxHeadless.Name())
	}

	other := NewDefaultKeyStore(KeyStoreOptions{GOOS: "windows", GeneratedDir: "/tmp/gen"})
	if other.Name() != "unsupported" {
		t.Errorf("windows keystore = %q, want unsupported", other.Name())
	}
	if _, err := other.Get(context.Background()); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("expected ErrKeyStoreUnavailable, got %v", err)
	}
	if err := other.Set(context.Background(), make([]byte, 32)); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("expected ErrKeyStoreUnavailable on Set, got %v", err)
	}
	if err := other.Delete(context.Background()); err != nil {
		t.Errorf("Delete on unsupported = %v, want nil", err)
	}
}

func TestMemoryKeyStoreAndFallback(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryKeyStore()
	if _, err := mem.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("expected ErrKeyNotFound, got %v", err)
	}
	if err := mem.Set(ctx, []byte("short")); err == nil {
		t.Fatal("expected error for invalid key length")
	}
	key := bytes.Repeat([]byte{0x2a}, 32)
	if err := mem.Set(ctx, key); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := mem.Get(ctx)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("Get = %x, %v", got, err)
	}

	fb := &FallbackKeyStore{
		Primary:   UnsupportedKeyStore{},
		Secondary: NewMemoryKeyStore(),
	}
	if err := fb.Set(ctx, key); err != nil {
		t.Fatalf("Fallback Set: %v", err)
	}
	got, err = fb.Get(ctx)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("Fallback Get = %x, %v", got, err)
	}
	if err := fb.Delete(ctx); err != nil {
		t.Fatalf("Fallback Delete: %v", err)
	}
	if _, err := fb.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("expected ErrKeyNotFound after delete, got %v", err)
	}
	if fb.Name() != "unsupported+memory" {
		t.Errorf("Fallback Name = %q", fb.Name())
	}

	// Primary ErrKeyNotFound + Secondary ErrKeyStoreUnavailable returns ErrKeyNotFound.
	fb2 := &FallbackKeyStore{Primary: NewMemoryKeyStore(), Secondary: UnsupportedKeyStore{}}
	if _, err := fb2.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("fb2 Get = %v, want ErrKeyNotFound", err)
	}
	// Primary ErrKeyStoreLocked + Secondary ErrKeyNotFound preserves ErrKeyStoreLocked.
	fb3 := &FallbackKeyStore{Primary: lockedKeyStore{}, Secondary: NewMemoryKeyStore()}
	if _, err := fb3.Get(ctx); !errors.Is(err, ErrKeyStoreLocked) {
		t.Errorf("fb3 Get = %v, want ErrKeyStoreLocked", err)
	}
	// Primary succeeds on Set/Get.
	primary := NewMemoryKeyStore()
	fb4 := &FallbackKeyStore{Primary: primary, Secondary: NewMemoryKeyStore()}
	if err := fb4.Set(ctx, key); err != nil {
		t.Fatalf("fb4 Set: %v", err)
	}
	if got4, err := fb4.Get(ctx); err != nil || !bytes.Equal(got4, key) {
		t.Fatalf("fb4 Get = %x, %v", got4, err)
	}

	// Deleting when Primary is locked surfaces partial-deletion error unless cache was explicitly recorded for Secondary.
	fbLocked := &FallbackKeyStore{Primary: lockedKeyStore{}, Secondary: NewMemoryKeyStore()}
	if err := fbLocked.Delete(ctx); !errors.Is(err, ErrKeyStoreLocked) {
		t.Errorf("expected locked partial-delete error, got %v", err)
	}
	if err := fbLocked.DeleteForRecordedBackend(ctx, "secret-tool"); !errors.Is(err, ErrKeyStoreLocked) {
		t.Errorf("expected locked partial-delete error for secret-tool backend, got %v", err)
	}

	fbPrimaryUnavail := &FallbackKeyStore{Primary: unavailableDeleteStore{name: "secret-tool"}, Secondary: NewMemoryKeyStore()}
	if err := fbPrimaryUnavail.DeleteForRecordedBackend(ctx, "secret-tool"); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("expected partial-delete failure when secret-tool key unreachable, got %v", err)
	}
	if err := fbPrimaryUnavail.DeleteForRecordedBackend(ctx, "memory"); err != nil {
		t.Errorf("expected clean delete when secondary was recorded backend, got %v", err)
	}

	// GetForBackend queries the recorded backend explicitly and falls back otherwise.
	secOnly := NewMemoryKeyStore()
	_ = secOnly.Set(ctx, bytes.Repeat([]byte{0x77}, 32))
	fbNamed := &FallbackKeyStore{
		Primary:   unavailableDeleteStore{name: "secret-tool"},
		Secondary: secOnly,
	}
	if k, err := fbNamed.GetForBackend(ctx, "memory"); err != nil || !bytes.Equal(k, bytes.Repeat([]byte{0x77}, 32)) {
		t.Fatalf("GetForBackend(secondary) = %x, %v", k, err)
	}
	if _, err := fbNamed.GetForBackend(ctx, "secret-tool"); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Fatalf("GetForBackend(primary) = %v, want ErrKeyStoreUnavailable", err)
	}
	if k, err := fbNamed.GetForBackend(ctx, "unknown"); err != nil || !bytes.Equal(k, bytes.Repeat([]byte{0x77}, 32)) {
		t.Fatalf("GetForBackend(default fallback) = %x, %v", k, err)
	}
}

type unavailableDeleteStore struct {
	UnsupportedKeyStore
	name string
}

func (u unavailableDeleteStore) Name() string                 { return u.name }
func (u unavailableDeleteStore) Delete(context.Context) error { return ErrKeyStoreUnavailable }

func TestMacOSKeychainStore(t *testing.T) {
	ctx := context.Background()
	key := bytes.Repeat([]byte{0x42}, 32)
	encoded := base64.RawURLEncoding.EncodeToString(key)

	t.Run("Set Get Delete via stdin", func(t *testing.T) {
		runner := execRunner.NewMockRunner()
		var stored string
		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			if !c.ProcessGroup() {
				t.Error("expected ProcessGroup=true on security command")
			}
			if len(c.Args) > 0 && c.Args[0] == "-i" {
				data, _ := io.ReadAll(c.Stdin())
				line := strings.TrimSpace(string(data))
				if !strings.HasPrefix(line, "add-generic-password -U -s svc -a acct -w ") {
					t.Errorf("unexpected security -i stdin: %q", line)
				}
				stored = strings.TrimPrefix(line, "add-generic-password -U -s svc -a acct -w ")
				return nil
			}
			if len(c.Args) > 0 && c.Args[0] == "find-generic-password" {
				if stored == "" {
					_, _ = c.Stderr().Write([]byte("security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain."))
					return errors.New("exit status 44")
				}
				_, _ = c.Stdout().Write([]byte(stored + "\n"))
				return nil
			}
			if len(c.Args) > 0 && c.Args[0] == "delete-generic-password" {
				if stored == "" {
					_, _ = c.Stderr().Write([]byte("The specified item could not be found in the keychain."))
					return errors.New("exit status 44")
				}
				stored = ""
				return nil
			}
			return nil
		})

		store := NewMacOSKeychainStore(runner, "svc", "acct")
		if _, err := store.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
			t.Fatalf("initial Get = %v, want ErrKeyNotFound", err)
		}
		if err := store.Set(ctx, key); err != nil {
			t.Fatalf("Set: %v", err)
		}
		if stored != encoded {
			t.Fatalf("stored = %q, want %q", stored, encoded)
		}
		got, err := store.Get(ctx)
		if err != nil || !bytes.Equal(got, key) {
			t.Fatalf("Get = %x, %v", got, err)
		}
		if err := store.Delete(ctx); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		// Deleting when already absent succeeds.
		if err := store.Delete(ctx); err != nil {
			t.Fatalf("Delete absent: %v", err)
		}
	})

	t.Run("locked keychain over SSH returns ErrKeyStoreLocked without leaking stderr", func(t *testing.T) {
		const rawSentinel = "SECRET_STDERR_SENTINEL"
		runner := execRunner.NewMockRunner()
		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			_, _ = c.Stderr().Write([]byte("security: SecKeychainItemCopyContent: User interaction is not allowed. " + rawSentinel))
			return errors.New("exit status 36")
		})
		store := NewMacOSKeychainStore(runner, "svc", "acct")
		_, err := store.Get(ctx)
		if !errors.Is(err, ErrKeyStoreLocked) {
			t.Fatalf("got %v, want ErrKeyStoreLocked", err)
		}
		if strings.Contains(err.Error(), rawSentinel) {
			t.Fatalf("raw stderr leaked into keychain error: %q", err.Error())
		}
	})

	t.Run("validation and malformed outputs", func(t *testing.T) {
		runner := execRunner.NewMockRunner()
		badLabels := NewMacOSKeychainStore(runner, "bad svc", "acct")
		if err := badLabels.Set(ctx, key); err == nil {
			t.Error("expected label whitespace error")
		}
		if _, err := badLabels.Get(ctx); err == nil {
			t.Error("expected label whitespace error on Get")
		}
		if err := badLabels.Delete(ctx); err == nil {
			t.Error("expected label whitespace error on Delete")
		}

		nilRunner := NewMacOSKeychainStore(nil, "svc", "acct")
		if err := nilRunner.Set(ctx, key); !errors.Is(err, ErrKeyStoreUnavailable) {
			t.Errorf("nil runner = %v, want ErrKeyStoreUnavailable", err)
		}

		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			_, _ = c.Stdout().Write([]byte("not-valid-base64!!!"))
			return nil
		})
		store := NewMacOSKeychainStore(runner, "svc", "acct")
		if _, err := store.Get(ctx); err == nil {
			t.Error("expected base64 decode error")
		}

		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			_, _ = c.Stdout().Write([]byte(base64.RawURLEncoding.EncodeToString([]byte("short"))))
			return nil
		})
		if _, err := store.Get(ctx); err == nil {
			t.Error("expected key length error")
		}

		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			return osexec.ErrNotFound
		})
		if _, err := store.Get(ctx); !errors.Is(err, ErrKeyStoreUnavailable) {
			t.Errorf("expected ErrKeyStoreUnavailable on ErrNotFound, got %v", err)
		}

		// security -i exits 0 but emits error text on stderr.
		runner.RegisterFunc("security", func(c *execRunner.MockCmd) error {
			_, _ = c.Stderr().Write([]byte("security: SecKeychainAddGenericPassword: User interaction is not allowed."))
			return nil
		})
		if err := store.Set(ctx, key); !errors.Is(err, ErrKeyStoreLocked) {
			t.Errorf("expected ErrKeyStoreLocked on security -i stderr failure, got %v", err)
		}
	})
}

func TestSecretToolStore(t *testing.T) {
	ctx := context.Background()
	key := bytes.Repeat([]byte{0x55}, 32)

	runner := execRunner.NewMockRunner()
	var stored string
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		if len(c.Args) == 0 {
			return errors.New("missing args")
		}
		switch c.Args[0] {
		case "store":
			b, _ := io.ReadAll(c.Stdin())
			stored = string(b)
			return nil
		case "lookup":
			if stored == "" {
				return errors.New("exit status 1")
			}
			_, _ = c.Stdout().Write([]byte(stored))
			return nil
		case "clear":
			stored = ""
			return nil
		}
		return nil
	})

	store := NewSecretToolStore(runner, "svc", "acct")
	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("initial Get = %v, want ErrKeyNotFound", err)
	}
	if err := store.Set(ctx, key); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := store.Get(ctx)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("Get = %x, %v", got, err)
	}
	if err := store.Delete(ctx); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// Missing D-Bus Secret Service returns ErrKeyStoreUnavailable without leaking stderr.
	const stSentinel = "DBUS_STDERR_SENTINEL"
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		_, _ = c.Stderr().Write([]byte("secret-tool: Cannot autolaunch D-Bus without X11 $DISPLAY " + stSentinel))
		return errors.New("exit status 1")
	})
	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyStoreUnavailable) || strings.Contains(err.Error(), stSentinel) {
		t.Fatalf("got %v, want ErrKeyStoreUnavailable without raw stderr", err)
	}

	// Locked secret service returns ErrKeyStoreLocked.
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		_, _ = c.Stderr().Write([]byte("collection is locked"))
		return errors.New("exit status 1")
	})
	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyStoreLocked) {
		t.Fatalf("got %v, want ErrKeyStoreLocked", err)
	}

	// Invalid key length on Set / Get.
	if err := store.Set(ctx, []byte("short")); err == nil {
		t.Error("expected Set length error")
	}
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		_, _ = c.Stdout().Write([]byte(base64.RawURLEncoding.EncodeToString([]byte("short"))))
		return nil
	})
	if _, err := store.Get(ctx); err == nil {
		t.Error("expected Get length error")
	}

	// Delete surfaces locked/unavailable/generic errors without leaking raw stderr.
	const rawLeakSentinel = "PRIVATE_STDERR_LEAK_CHECK"
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		_, _ = c.Stderr().Write([]byte("collection is locked " + rawLeakSentinel))
		return errors.New("exit status 1")
	})
	if err := store.Delete(ctx); !errors.Is(err, ErrKeyStoreLocked) || strings.Contains(err.Error(), rawLeakSentinel) {
		t.Errorf("locked Delete = %v", err)
	}
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		return osexec.ErrNotFound
	})
	if err := store.Delete(ctx); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("ErrNotFound Delete = %v", err)
	}
	runner.RegisterFunc("secret-tool", func(c *execRunner.MockCmd) error {
		_, _ = c.Stderr().Write([]byte("unexpected error " + rawLeakSentinel))
		return errors.New("exit status 1")
	})
	if err := store.Delete(ctx); err == nil || strings.Contains(err.Error(), rawLeakSentinel) {
		t.Errorf("generic Delete = %v", err)
	}

	nilRunner := NewSecretToolStore(nil, "svc", "acct")
	if _, err := nilRunner.Get(ctx); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("nil runner Get = %v", err)
	}
	if err := nilRunner.Set(ctx, key); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("nil runner Set = %v", err)
	}
	if err := nilRunner.Delete(ctx); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("nil runner Delete = %v", err)
	}
}

type fakeKeyctlSys struct {
	keys    map[string]int
	payload map[int][]byte
	nextID  int
	err     error
}

func (f *fakeKeyctlSys) AddKey(_, desc string, payload []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.keys == nil {
		f.keys = make(map[string]int)
		f.payload = make(map[int][]byte)
	}
	f.nextID++
	id := f.nextID
	f.keys[desc] = id
	cp := make([]byte, len(payload))
	copy(cp, payload)
	f.payload[id] = cp
	return id, nil
}

func (f *fakeKeyctlSys) Search(_, desc string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	id, ok := f.keys[desc]
	if !ok {
		return 0, ErrKeyNotFound
	}
	return id, nil
}

func (f *fakeKeyctlSys) Read(id int, buf []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	p, ok := f.payload[id]
	if !ok {
		return 0, ErrKeyNotFound
	}
	copy(buf, p)
	return len(p), nil
}

func (f *fakeKeyctlSys) Unlink(id int) error {
	for k, v := range f.keys {
		if v == id {
			delete(f.keys, k)
		}
	}
	return nil
}

func (f *fakeKeyctlSys) Revoke(id int) error {
	delete(f.payload, id)
	return nil
}

func TestKeyctlStore(t *testing.T) {
	ctx := context.Background()
	sys := &fakeKeyctlSys{}
	store := &KeyctlStore{description: "svc:acct", sys: sys}

	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("initial Get = %v, want ErrKeyNotFound", err)
	}
	key := bytes.Repeat([]byte{0x77}, 32)
	if err := store.Set(ctx, key); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got, err := store.Get(ctx)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("Get = %x, %v", got, err)
	}
	if err := store.Delete(ctx); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Get(ctx); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("after Delete Get = %v, want ErrKeyNotFound", err)
	}

	// Length validation and delete when already absent.
	if err := store.Set(ctx, []byte("short")); err == nil {
		t.Error("expected key length error on Set")
	}
	if err := store.Delete(ctx); err != nil {
		t.Errorf("Delete absent = %v, want nil", err)
	}
	// On non-Linux hosts, NewKeyctlStore returns ErrKeyStoreUnavailable via osKeyctlSyscalls.
	osStore := NewKeyctlStore("svc", "acct")
	if err := osStore.Set(ctx, key); err != nil && !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("osStore.Set unexpected error: %v", err)
	}
	if _, err := osStore.Get(ctx); err != nil && !errors.Is(err, ErrKeyNotFound) && !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("osStore.Get unexpected error: %v", err)
	}
	if err := osStore.Delete(ctx); err != nil && !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("osStore.Delete unexpected error: %v", err)
	}

	// Unexpected key length in keyctl fails Get cleanly.
	_, _ = sys.AddKey("user", "svc:badlen", []byte("short"))
	badLenStore := &KeyctlStore{description: "svc:badlen", sys: sys}
	if _, err := badLenStore.Get(ctx); err == nil {
		t.Error("expected key length error in KeyctlStore.Get")
	}

	// Nil syscall wrapper reports ErrKeyStoreUnavailable cleanly.
	nilSysStore := &KeyctlStore{description: "svc:nil", sys: nil}
	if _, err := nilSysStore.Get(ctx); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("nilSys Get = %v", err)
	}
	if err := nilSysStore.Set(ctx, key); !errors.Is(err, ErrKeyStoreUnavailable) {
		t.Errorf("nilSys Set = %v", err)
	}
	if err := nilSysStore.Delete(ctx); err != nil {
		t.Errorf("nilSys Delete = %v", err)
	}
}
