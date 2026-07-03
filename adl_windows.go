//go:build windows

package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	adlOK                 = 0
	adlRegDeviceFunction1 = 0x00000001
	amdVendorID           = 1002 // ADL reports AMD's vendor ID as decimal 1002, not PCI 0x1002
	driverPathBufferSize  = 260
	allAdapters           = uintptr(0xFFFFFFFF) // ADL2_Adapter_AdapterInfoX3_Get reads -1 as "all adapters"
)

// adapterInfo mirrors the Windows layout of AMD's AdapterInfo struct.
// Layout matches adl_structures.h: every int32 field lands on a 4-byte
// boundary because the 256-byte char arrays are multiples of 4, so Go adds
// no padding. Total size is 1572 bytes.
type adapterInfo struct {
	Size           int32
	AdapterIndex   int32
	UDID           [256]byte
	BusNumber      int32
	DeviceNumber   int32
	FunctionNumber int32
	VendorID       int32
	AdapterName    [256]byte
	DisplayName    [256]byte
	Present        int32
	Exist          int32
	DriverPath     [256]byte
	DriverPathExt  [256]byte
	PNPString      [256]byte
	OSDisplayIndex int32
}

// Compile-time assertion that the Go struct matches the C layout.
var _ = [1]byte{}[unsafe.Sizeof(adapterInfo{})-1572]

// adapter is a single AMD GPU as seen by ADL.
type adapter struct {
	Index        int32
	Name         string
	RegistryPath string // strDriverPathExt, e.g. "{guid}\0000"
}

// adl wraps the subset of AMD Display Library (atiadlxx.dll) calls needed to
// configure the global FSR override.
type adl struct {
	dll        *windows.LazyDLL
	ucrtMalloc *windows.LazyProc
	context    uintptr

	create     *windows.LazyProc
	destroy    *windows.LazyProc
	infoX3     *windows.LazyProc
	access     *windows.LazyProc
	driverPath *windows.LazyProc
	regStrSet  *windows.LazyProc
}

// newADL loads atiadlxx.dll, creates an ADL2 context, and resolves the procs
// used by this program. The memory allocator passed to ADL uses ucrtbase's
// malloc so it matches the CRT that atiadlxx.dll frees with internally —
// matching the reference C++ build (which links the VC++ runtime / ucrt).
func newADL() (*adl, error) {
	a := &adl{dll: windows.NewLazySystemDLL("atiadlxx.dll")}

	// atiadlxy.dll is the 32-bit-named fallback some installs ship; try it
	// only if the primary load failed.
	if err := a.dll.Load(); err != nil {
		fallback := windows.NewLazySystemDLL("atiadlxy.dll")
		if err := fallback.Load(); err != nil {
			return nil, fmt.Errorf("atiadlxx.dll not found: %w", err)
		}
		a.dll = fallback
	}

	// ucrt allocator so ADL's internal free matches the allocations made
	// through the callback (ucrtbase is the CRT atiadlxx.dll links against).
	ucrt := windows.NewLazySystemDLL("ucrtbase.dll")
	a.ucrtMalloc = ucrt.NewProc("malloc")
	if err := a.ucrtMalloc.Find(); err != nil {
		return nil, fmt.Errorf("ucrtbase malloc: %w", err)
	}

	alloc := windows.NewCallback(func(size uintptr) uintptr {
		r, _, _ := a.ucrtMalloc.Call(size)
		if r == 0 {
			panic("ADL memory allocator returned NULL")
		}
		return r
	})

	a.create = a.dll.NewProc("ADL2_Main_Control_Create")
	a.destroy = a.dll.NewProc("ADL2_Main_Control_Destroy")
	a.infoX3 = a.dll.NewProc("ADL2_Adapter_AdapterInfoX3_Get")
	a.access = a.dll.NewProc("ADL2_Adapter_Accessibility_Get")
	a.driverPath = a.dll.NewProc("ADL2_Driver_Path_Get")
	a.regStrSet = a.dll.NewProc("ADL2_Adapter_RegValueString_Set")

	for _, p := range []*windows.LazyProc{a.create, a.destroy, a.infoX3, a.access, a.driverPath, a.regStrSet} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("ADL proc %s: %w", p.Name, err)
		}
	}

	var ctx uintptr
	r, _, _ := a.create.Call(alloc, 1, uintptr(unsafe.Pointer(&ctx)))
	if r != adlOK {
		return nil, fmt.Errorf("ADL2_Main_Control_Create failed: ADL error %d", int32(r))
	}
	a.context = ctx
	return a, nil
}

// Close releases the ADL context. Safe because allocations made through the
// ucrt-backed callback are freed by atiadlxx's matching ucrt free.
func (a *adl) Close() {
	if a.context != 0 {
		_, _, _ = a.destroy.Call(a.context)
		a.context = 0
	}
}

// adapters returns every accessible AMD GPU known to ADL.
func (a *adl) adapters() ([]adapter, error) {
	var count int32
	var list *adapterInfo
	r, _, _ := a.infoX3.Call(a.context, allAdapters, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&list)))
	if r != adlOK {
		return nil, fmt.Errorf("ADL2_Adapter_AdapterInfoX3_Get failed: ADL error %d", int32(r))
	}
	if count == 0 || list == nil {
		return nil, errors.New("no adapters reported by ADL")
	}

	// list points to ADL-allocated (foreign) memory; the struct holds no Go
	// pointers, so the GC never follows it into Go heap. Slice over it for the
	// duration of this synchronous read and copy fields out before returning.
	infos := unsafe.Slice(list, count)
	var out []adapter
	seen := make(map[string]bool)
	for i := int32(0); i < count; i++ {
		ai := &infos[i]
		if ai.VendorID != amdVendorID {
			continue
		}
		if !a.adapterAccessible(ai.AdapterIndex) {
			continue
		}
		// One physical GPU can surface under two ADL index handles; dedupe by
		// PNP string so each GPU is listed once (matches the reference).
		if pnp := windows.ByteSliceToString(ai.PNPString[:]); pnp != "" {
			if seen[pnp] {
				continue
			}
			seen[pnp] = true
		}
		name := windows.ByteSliceToString(ai.AdapterName[:])
		if name == "" {
			name = windows.ByteSliceToString(ai.DisplayName[:])
		}
		out = append(out, adapter{
			Index:        ai.AdapterIndex,
			Name:         name,
			RegistryPath: windows.ByteSliceToString(ai.DriverPathExt[:]),
		})
	}
	return out, nil
}

func (a *adl) adapterAccessible(idx int32) bool {
	var access int32
	r, _, _ := a.access.Call(a.context, uintptr(uint32(idx)), uintptr(unsafe.Pointer(&access)))
	return r == adlOK
}

// driverDirectory returns the AMD driver installation directory as reported by
// ADL (used to locate the default amdxcffx64.dll).
func (a *adl) driverDirectory(idx int32) (string, error) {
	var buf [driverPathBufferSize]byte
	r, _, _ := a.driverPath.Call(a.context, uintptr(uint32(idx)), driverPathBufferSize, uintptr(unsafe.Pointer(&buf[0])))
	if r != adlOK {
		return "", fmt.Errorf("ADL2_Driver_Path_Get failed: ADL error %d", int32(r))
	}
	return windows.ByteSliceToString(buf[:]), nil
}

// setRegistryString writes a driver registry value via ADL
// (ADL2_Adapter_RegValueString_Set), routing through the driver so it is
// notified of the change rather than hand-editing the registry.
func (a *adl) setRegistryString(idx int32, subKey, name, value string) error {
	if value == "" {
		return errors.New("empty registry value")
	}
	w, err := windows.UTF16FromString(value)
	if err != nil {
		return fmt.Errorf("encode registry value: %w", err)
	}
	// ADL expects the byte size of the UTF-16 content excluding the null
	// terminator, matching the reference: keyValue.size() * sizeof(WCHAR).
	size := int32((len(w) - 1) * 2)

	subKeyB := cstrBytes(subKey)
	nameB := cstrBytes(name)

	r, _, _ := a.regStrSet.Call(
		a.context,
		uintptr(uint32(idx)),
		adlRegDeviceFunction1,
		uintptr(unsafe.Pointer(&subKeyB[0])),
		uintptr(unsafe.Pointer(&nameB[0])),
		uintptr(size),
		uintptr(unsafe.Pointer(&w[0])),
	)
	if r != adlOK {
		return fmt.Errorf("ADL2_Adapter_RegValueString_Set failed: ADL error %d", int32(r))
	}
	return nil
}

// cstrBytes returns a NUL-terminated copy of s as a []byte whose &b[0] can be
// passed to a syscall.
func cstrBytes(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}
