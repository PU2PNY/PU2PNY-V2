package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// A hung MMDVM board stays hung when the Raspberry restarts, because its power is never cut.
// The boards of the MMDVM_HS family have the reset wired to GPIO 21 and BOOT0 to GPIO 20;
// the official firmware installer (install_fw_hshat.sh, "-i 20,-21,21:-20,21") uses the same
// pins. BOOT0 low and a short pulse on the reset is the same as unplugging the board.

const (
	modemBootGPIO  = 20
	modemResetGPIO = 21
)

const (
	gpioChipInfo  = 0x8044B401 // GPIO_GET_CHIPINFO_IOCTL
	gpioLineReq   = 0xC250B407 // GPIO_V2_GET_LINE_IOCTL
	gpioSetValues = 0xC010B40F // GPIO_V2_LINE_SET_VALUES_IOCTL
)

func ioctl(fd uintptr, req uintptr, b []byte) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&b[0]))); e != 0 {
		return e
	}
	return nil
}

// gpioRequest builds struct gpio_v2_line_request: the two lines as outputs, both low.
func gpioRequest(a, b uint32) []byte {
	r := make([]byte, 592)
	le := binary.LittleEndian
	le.PutUint32(r[0:], a)
	le.PutUint32(r[4:], b)
	copy(r[256:287], "pu2pny-mmdvm")
	le.PutUint64(r[288:], 1<<3) // GPIO_V2_LINE_FLAG_OUTPUT
	le.PutUint32(r[560:], 2)    // num_lines
	return r
}

var resetModem = func() bool {
	if !strings.Contains(raspberryModel(), "Raspberry Pi") {
		return false // other boards wire these pins differently
	}
	chips, _ := filepath.Glob("/dev/gpiochip*")
	for _, p := range chips {
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		info := make([]byte, 68)
		if ioctl(f.Fd(), gpioChipInfo, info) != nil || !strings.HasPrefix(string(info[32:64]), "pinctrl-") {
			f.Close()
			continue
		}
		req := gpioRequest(modemBootGPIO, modemResetGPIO)
		err = ioctl(f.Fd(), gpioLineReq, req)
		f.Close()
		if err != nil {
			note("ERRO", "placa MMDVM: não consegui usar os pinos de reinício: %v", err)
			return false
		}
		fd := uintptr(binary.LittleEndian.Uint32(req[588:]))
		time.Sleep(100 * time.Millisecond)
		v := make([]byte, 16)
		binary.LittleEndian.PutUint64(v[0:], 2) // the reset goes high, BOOT0 stays low
		binary.LittleEndian.PutUint64(v[8:], 3)
		err = ioctl(fd, gpioSetValues, v)
		time.Sleep(100 * time.Millisecond)
		_ = syscall.Close(int(fd)) // the pins go back to inputs, as when it is turned on
		time.Sleep(1500 * time.Millisecond)
		return err == nil
	}
	return false
}

// reviveModem restarts the board when it does not answer at all. Any other error is not
// solved by this, and a port by USB has no such pins.
func reviveModem() bool {
	if !strings.Contains(radioLastError(), "Unable to read the firmware version") || strings.Contains(detectModemPortPath(), "USB") || strings.Contains(detectModemPortPath(), "ACM") {
		return false
	}
	if !resetModem() {
		note("AVISO", "placa MMDVM travada, e nesta placa não dá para reiniciá-la sozinho: desligue da tomada por 10 segundos")
		return false
	}
	netLog("placa MMDVM travada: reiniciei só a placa, sem desligar o hotspot")
	return true
}
