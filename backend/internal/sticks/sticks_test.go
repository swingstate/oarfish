package sticks

import (
	"os"
	"path/filepath"
	"testing"
)

// Fake lays out sysfs for one stick.
func fake(t *testing.T, root, tty, port, serial string) {
	t.Helper()
	dev := filepath.Join(root, "sys/devices/usb1", port)
	iface := filepath.Join(dev, port+":1.0")
	for path, text := range map[string]string{
		filepath.Join(dev, "idVendor"): "10c4\n", filepath.Join(dev, "idProduct"): "ea60\n",
		filepath.Join(dev, "serial"): serial, filepath.Join(dev, "product"): "Zigbee Stick\n",
		filepath.Join(iface, "bInterfaceNumber"): "00\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	class := filepath.Join(root, "sys/class/tty", tty)
	if err := os.MkdirAll(class, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(iface, tty), filepath.Join(class, "device")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(iface, tty), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	fake(t, root, "ttyUSB0", "1-1", "ab12\n")
	// The console of the board is never offered.
	fake(t, root, "ttyAMA0", "1-2", "cd34\n")
	got := List(root)
	if len(got) != 1 || got[0] != (Stick{ID: "10c4:ea60:ab12:00", Name: "Zigbee Stick", Tty: "ttyUSB0"}) {
		t.Fatalf("%+v", got)
	}
	// A serial that could change a rule counts as none.
	fake(t, root, "ttyUSB1", "1-3", `a", RUN+="x`)
	if got := List(root); len(got) != 2 || got[1].ID != "10c4:ea60::00" {
		t.Fatalf("%+v", got)
	}
	// Two that look the same are left out.
	fake(t, root, "ttyUSB2", "1-4", "ab12\n")
	if got := List(root); len(got) != 1 || got[0].Tty != "ttyUSB1" {
		t.Fatalf("%+v", got)
	}
}
