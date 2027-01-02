package cli

import (
	"os"
	"os/user"
	"syscall"
	"unsafe"
)

// Windows ignores 0600 on creation. Give only the owner access from the outset.
func createKeyFile(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	owner, err := user.Current()
	if err != nil {
		return nil, err
	}
	convert := syscall.NewLazyDLL("advapi32.dll").NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	sddl := syscall.StringToUTF16Ptr("D:P(A;;FA;;;" + owner.Uid + ")")
	var descriptor syscall.Handle
	ok, _, err := convert.Call(uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&descriptor)), 0)
	if ok == 0 {
		return nil, err
	}
	defer syscall.LocalFree(descriptor)
	var attrs syscall.SecurityAttributes
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	attrs.SecurityDescriptor = uintptr(descriptor)
	handle, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, &attrs, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), path), nil
}
