//go:build windows

package secrets

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsFileDeleteChild windows.ACCESS_MASK = 0x00000040

func verifyTrustedInfo(path string, info os.FileInfo) error {
	// In-memory test filesystems provide nil Sys() and POSIX permission bits only.
	if info.Sys() == nil {
		if perm := info.Mode().Perm(); perm&0022 != 0 {
			return fmt.Errorf("path %q has group/world-writable permissions %04o", path, perm)
		}
		return nil
	}

	sd, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION,
	)
	if err != nil {
		return fmt.Errorf("inspecting Windows security info for %q: %w", path, err)
	}
	if sd == nil {
		return fmt.Errorf("missing Windows security descriptor for %q", path)
	}

	tokenUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tokenUser == nil || tokenUser.User.Sid == nil {
		return fmt.Errorf("resolving current Windows user SID: %w", err)
	}
	userSID := tokenUser.User.Sid
	systemSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return fmt.Errorf("resolving LocalSystem SID: %w", err)
	}
	adminsSID, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return fmt.Errorf("resolving Builtin Administrators SID: %w", err)
	}

	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return fmt.Errorf("resolving owner SID for %q: %w", path, err)
	}
	if !isTrustedWindowsSID(owner, userSID, systemSID, adminsSID) {
		return fmt.Errorf("path %q is owned by untrusted Windows principal", path)
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("reading DACL for %q: %w", path, err)
	}
	if dacl == nil {
		return fmt.Errorf("path %q has an unprotected NULL DACL", path)
	}

	const writeAccessMask = windows.GENERIC_WRITE |
		windows.GENERIC_ALL |
		windows.FILE_WRITE_DATA |
		windows.FILE_APPEND_DATA |
		windows.FILE_WRITE_EA |
		windows.FILE_WRITE_ATTRIBUTES |
		windows.DELETE |
		windowsFileDeleteChild |
		windows.WRITE_DAC |
		windows.WRITE_OWNER

	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil || ace == nil {
			return fmt.Errorf("inspecting ACL entry %d on %q: %w", i, path, err)
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("unsupported ACL entry type %d on %q", ace.Header.AceType, path)
		}
		if ace.Mask&writeAccessMask == 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !isTrustedWindowsSID(sid, userSID, systemSID, adminsSID) {
			return fmt.Errorf("path %q grants write access to untrusted Windows principal", path)
		}
	}
	return nil
}

func isTrustedWindowsSID(sid, userSID, systemSID, adminsSID *windows.SID) bool {
	if sid == nil {
		return false
	}
	return sid.Equals(userSID) || sid.Equals(systemSID) || sid.Equals(adminsSID)
}
