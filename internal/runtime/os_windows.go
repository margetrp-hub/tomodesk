//go:build windows

package runtime

import (
	"archive/zip"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	u32                          = syscall.NewLazyDLL("user32.dll")
	procGetWindowTextW           = u32.NewProc("GetWindowTextW")
	procGetWindowLongW           = u32.NewProc("GetWindowLongW")
	procSetWindowLongW           = u32.NewProc("SetWindowLongW")
	procSetWindowPos             = u32.NewProc("SetWindowPos")
	procEnumWindows              = u32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = u32.NewProc("GetWindowThreadProcessId")
	procShowWindow               = u32.NewProc("ShowWindow")
	shell32                      = syscall.NewLazyDLL("shell32.dll")
	procShellExecute             = shell32.NewProc("ShellExecuteW")
	ole32                        = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx           = ole32.NewProc("CoInitializeEx")
	procCoUninitialize           = ole32.NewProc("CoUninitialize")
	procCoCreateInstance         = ole32.NewProc("CoCreateInstance")
	advapi32                     = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW          = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW           = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW          = advapi32.NewProc("RegDeleteValueW")
	comdlg32                     = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileNameW         = comdlg32.NewProc("GetOpenFileNameW")
	mainHwnd                     uintptr
)

const (
	createNoWindow    = 0x08000000
	createNewConsole  = 0x00000010
	keySetValueAccess = 0x0002
	regTypeSZ         = 1
	regTypeExpandSZ   = 2
	ofnHideReadOnly   = 0x00000004
	ofnNoChangeDir    = 0x00000008
	ofnPathMustExist  = 0x00000800
	ofnFileMustExist  = 0x00001000
	ofnExplorer       = 0x00080000
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidShellLink  = winGUID{0x00021401, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIShellLinkW  = winGUID{0x000214F9, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIPersistFile = winGUID{0x0000010b, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

type comObject struct {
	vtbl *[32]uintptr
}

func comVCall(obj *comObject, methodIdx int, args ...uintptr) uintptr {
	fn := obj.vtbl[methodIdx]
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(unsafe.Pointer(obj)))
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func minimizeWindow() {
	if mainHwnd != 0 {
		procShowWindow.Call(mainHwnd, 6) // SW_MINIMIZE
	}
}

func openWindow(url string) {
	if edge := findEdge(); edge != "" {
		cmd := exec.Command(edge, "--app="+url,
			fmt.Sprintf("--window-size=%d,%d", winW, winH),
			"--user-data-dir="+filepath.Join(appData(), appName, "edge"),
			"--no-first-run", "--no-default-browser-check",
			"--disable-features=Windows10CustomTitlebar,Windows11CustomTitlebar")
		cmd.Start()
		go pinWindow(url)
		return
	}
	openSystemTarget(url)
}

func pinWindow(url string) {
	u, err := neturlParse(url)
	if err != nil {
		return
	}
	want := u.Host
	for i := 0; i < 24; i++ {
		time.Sleep(350 * time.Millisecond)
		found := uintptr(0)
		cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			buf := make([]uint16, 256)
			procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), 256)
			if strings.TrimSpace(syscall.UTF16ToString(buf)) != want {
				return 1
			}
			found = hwnd
			return 0
		})
		procEnumWindows.Call(cb, 0)
		if found == 0 {
			continue
		}
		style, _, _ := procGetWindowLongW.Call(found, gwlStyleIdx)
		clean := (style &^ wsCaption) | wsThickFrame | wsMaximizeBox | wsMinimizeBox | wsSysMenu
		if clean != style {
			procSetWindowLongW.Call(found, gwlStyleIdx, clean)
		}
		roundCorners(found)
		procSetWindowPos.Call(found, 0, 0, 0, winW, winH, swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChange)
		mainHwnd = found
	}
}

func findEdge() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
	} {
		if exists(p) {
			return p
		}
	}
	if p, err := exec.LookPath("msedge.exe"); err == nil {
		return p
	}
	return ""
}

func isAllowedShellExecuteURI(trimmed string) bool {
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00") {
		return false
	}
	lu := strings.ToLower(trimmed)
	if !strings.HasPrefix(lu, "https://") &&
		!strings.HasPrefix(lu, "magpie://") &&
		!strings.HasPrefix(lu, "cherrystudio://providers/api-keys?") {
		return false
	}
	u, err := neturl.Parse(trimmed)
	if err != nil || u.User != nil {
		return false
	}
	return true
}

func shellExecuteOpenURI(uri string) error {
	trimmed := strings.TrimSpace(uri)
	if !isAllowedShellExecuteURI(trimmed) {
		return fmt.Errorf("不支持或包含非法凭据的协议链接")
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	uriPtr, err := syscall.UTF16PtrFromString(trimmed)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecute.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(uriPtr)),
		0,
		0,
		1, // SW_SHOWNORMAL
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(uriPtr)
	if r <= 32 {
		return fmt.Errorf("系统未能唤起目标链接 (code=%d): %v", r, callErr)
	}
	return nil
}

func shellExecuteInDir(targetPath, workDir string) error {
	target := strings.TrimSpace(targetPath)
	if target == "" || strings.ContainsAny(target, "\r\n\x00") {
		return fmt.Errorf("无效的目标路径")
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	var dirPtr *uint16
	var dirAddr uintptr
	if strings.TrimSpace(workDir) != "" {
		dirPtr, err = syscall.UTF16PtrFromString(workDir)
		if err != nil {
			return err
		}
		dirAddr = uintptr(unsafe.Pointer(dirPtr))
	}
	r, _, callErr := procShellExecute.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		0,
		dirAddr,
		1, // SW_SHOWNORMAL
	)
	runtime.KeepAlive(verbPtr)
	runtime.KeepAlive(filePtr)
	runtime.KeepAlive(dirPtr)
	if r <= 32 {
		return fmt.Errorf("打开本地目标失败 (code=%d): %v", r, callErr)
	}
	return nil
}

func openSystemTarget(target string) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return
	}
	if strings.Contains(trimmed, "://") {
		_ = shellExecuteOpenURI(trimmed)
		return
	}
	if exists(trimmed) {
		_ = shellExecuteInDir(trimmed, filepath.Dir(trimmed))
	}
}

func openFolderInFileManager(dir string) {
	if exists(dir) {
		_ = shellExecuteInDir(dir, "")
	}
}

func pickDirectoryDialog() string {
	ps := `Add-Type -AssemblyName System.Windows.Forms; $d=New-Object System.Windows.Forms.FolderBrowserDialog; if($d.ShowDialog() -eq 'OK'){ $d.SelectedPath }`
	out, _ := noConsoleCmd("powershell", "-NoProfile", "-STA", "-Command", ps).Output()
	return strings.TrimSpace(string(out))
}

// pickSkinMediaFileDialog 使用原生 Win32 comdlg32.dll GetOpenFileNameW 打开系统文件选择框（零子进程调用）。
func pickSkinMediaFileDialog(kind string) (string, error) {
	var filterStr, titleStr string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "splash":
		filterStr = "启动画面媒体 (*.png;*.jpg;*.jpeg;*.webp;*.gif;*.mp4;*.webm)\x00*.png;*.jpg;*.jpeg;*.webp;*.gif;*.mp4;*.webm\x00图片文件 (*.png;*.jpg;*.jpeg;*.webp;*.gif)\x00*.png;*.jpg;*.jpeg;*.webp;*.gif\x00视频文件 (*.mp4;*.webm)\x00*.mp4;*.webm\x00\x00"
		titleStr = "选择启动画面图片或视频"
	case "agtheme":
		filterStr = "Antigravity 主题包 (*.agtheme;*.zip)\x00*.agtheme;*.zip\x00Antigravity 主题文件 (*.agtheme)\x00*.agtheme\x00ZIP 压缩包 (*.zip)\x00*.zip\x00\x00"
		titleStr = "选择 .agtheme 或 ZIP 主题包"
	default:
		filterStr = "桌面背景图片 (*.png;*.jpg;*.jpeg;*.webp)\x00*.png;*.jpg;*.jpeg;*.webp\x00支持的图片文件 (*.png;*.jpg;*.jpeg;*.webp;*.gif)\x00*.png;*.jpg;*.jpeg;*.webp;*.gif\x00\x00"
		titleStr = "选择高清桌面背景图片"
	}

	filterUTF16 := utf16.Encode([]rune(filterStr))
	titlePtr, err := syscall.UTF16PtrFromString(titleStr)
	if err != nil {
		return "", err
	}
	fileBuf := make([]uint16, 4096)

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	var ofn openFileNameW
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.hwndOwner = mainHwnd
	ofn.lpstrFilter = &filterUTF16[0]
	ofn.nFilterIndex = 1
	ofn.lpstrFile = &fileBuf[0]
	ofn.nMaxFile = uint32(len(fileBuf))
	ofn.lpstrTitle = titlePtr
	ofn.flags = ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly

	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	runtime.KeepAlive(filterUTF16)
	runtime.KeepAlive(titlePtr)
	runtime.KeepAlive(fileBuf)
	runtime.KeepAlive(&ofn)

	if ret == 0 {
		return "", nil
	}
	return strings.TrimSpace(syscall.UTF16ToString(fileBuf)), nil
}

func skinMediaOpenFileStructSize() uintptr {
	return unsafe.Sizeof(openFileNameW{})
}

// createPlatformShortcut 使用原生 Win32 COM IShellLinkW + IPersistFile 创建 .lnk 快捷方式（零子进程调用）。
func createPlatformShortcut(lnkPath, targetPath, workDir string) error {
	if strings.TrimSpace(lnkPath) == "" || strings.TrimSpace(targetPath) == "" {
		return fmt.Errorf("快捷方式参数为空")
	}
	if !strings.HasSuffix(strings.ToLower(lnkPath), ".lnk") {
		lnkPath += ".lnk"
	}
	if workDir == "" {
		workDir = filepath.Dir(targetPath)
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	var psl *comObject
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&psl)),
	)
	if int32(hr) < 0 || psl == nil {
		return fmt.Errorf("初始化 IShellLinkW 失败 (0x%x)", uint32(hr))
	}
	defer comVCall(psl, 2) // Release

	tgtPtr, err := syscall.UTF16PtrFromString(targetPath)
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(workDir)
	if err != nil {
		return err
	}
	lnkPtr, err := syscall.UTF16PtrFromString(lnkPath)
	if err != nil {
		return err
	}

	if hr = comVCall(psl, 20, uintptr(unsafe.Pointer(tgtPtr))); int32(hr) < 0 {
		return fmt.Errorf("设置快捷方式目标失败 (0x%x)", uint32(hr))
	}
	_ = comVCall(psl, 9, uintptr(unsafe.Pointer(dirPtr)))

	var ppf *comObject
	hr = comVCall(psl, 0, uintptr(unsafe.Pointer(&iidIPersistFile)), uintptr(unsafe.Pointer(&ppf)))
	if int32(hr) < 0 || ppf == nil {
		return fmt.Errorf("获取 IPersistFile 失败 (0x%x)", uint32(hr))
	}
	defer comVCall(ppf, 2) // Release

	hr = comVCall(ppf, 6, uintptr(unsafe.Pointer(lnkPtr)), 1)
	runtime.KeepAlive(tgtPtr)
	runtime.KeepAlive(dirPtr)
	runtime.KeepAlive(lnkPtr)
	if int32(hr) < 0 {
		return fmt.Errorf("保存快捷方式失败 (0x%x)", uint32(hr))
	}
	return nil
}

func readWindowsShortcutTarget(lnkPath string) string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, 0x2)
	if hr == 0 || hr == 1 {
		defer procCoUninitialize.Call()
	}

	var psl *comObject
	hr, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		1,
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&psl)),
	)
	if int32(hr) < 0 || psl == nil {
		return ""
	}
	defer comVCall(psl, 2)

	var ppf *comObject
	hr = comVCall(psl, 0, uintptr(unsafe.Pointer(&iidIPersistFile)), uintptr(unsafe.Pointer(&ppf)))
	if int32(hr) < 0 || ppf == nil {
		return ""
	}
	defer comVCall(ppf, 2)

	lnkPtr, err := syscall.UTF16PtrFromString(lnkPath)
	if err != nil {
		return ""
	}
	hr = comVCall(ppf, 5, uintptr(unsafe.Pointer(lnkPtr)), 0) // IPersistFile::Load(STGM_READ)
	runtime.KeepAlive(lnkPtr)
	if int32(hr) < 0 {
		return ""
	}

	buf := make([]uint16, 520)
	hr = comVCall(psl, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0) // IShellLinkW::GetPath
	if int32(hr) < 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func createDesktopShortcutImpl() error {
	target, err := os.Executable()
	if err != nil || strings.TrimSpace(target) == "" {
		target = filepath.Join(exeDir(), windowTitle+".exe")
	}
	lnk := filepath.Join(homeDir(), "Desktop", shortcutName)
	return createPlatformShortcut(lnk, target, exeDir())
}

// ---------- 原生 Win32 HKCU 注册表读写（零 reg.exe 子进程调用，严格限定 HKEY_CURRENT_USER） ----------

func winRegQueryHKCUString(subKey, valueName string) (string, bool) {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return "", false
	}
	var hKey syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subPtr, 0, syscall.KEY_QUERY_VALUE, &hKey); err != nil {
		return "", false
	}
	defer syscall.RegCloseKey(hKey)

	var valPtr *uint16
	if valueName != "" {
		valPtr, err = syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return "", false
		}
	}
	var valType uint32
	var bufLen uint32
	if err := syscall.RegQueryValueEx(hKey, valPtr, nil, &valType, nil, &bufLen); err != nil || bufLen == 0 {
		return "", false
	}
	if valType != syscall.REG_SZ && valType != syscall.REG_EXPAND_SZ {
		return "", false
	}
	buf := make([]uint16, (bufLen/2)+1)
	if err := syscall.RegQueryValueEx(hKey, valPtr, nil, &valType, (*byte)(unsafe.Pointer(&buf[0])), &bufLen); err != nil {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func winRegSetHKCUString(subKey, valueName, val string, expandSZ bool) error {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	var hKey uintptr
	var disp uint32
	r, _, _ := procRegCreateKeyExW.Call(
		uintptr(syscall.HKEY_CURRENT_USER),
		uintptr(unsafe.Pointer(subPtr)),
		0,
		0,
		0,
		keySetValueAccess,
		0,
		uintptr(unsafe.Pointer(&hKey)),
		uintptr(unsafe.Pointer(&disp)),
	)
	runtime.KeepAlive(subPtr)
	if r != 0 {
		return syscall.Errno(r)
	}
	defer syscall.RegCloseKey(syscall.Handle(hKey))

	var nameAddr uintptr
	var namePtr *uint16
	if valueName != "" {
		namePtr, err = syscall.UTF16PtrFromString(valueName)
		if err != nil {
			return err
		}
		nameAddr = uintptr(unsafe.Pointer(namePtr))
	}
	utf16Val, err := syscall.UTF16FromString(val)
	if err != nil {
		return err
	}
	vType := uintptr(regTypeSZ)
	if expandSZ {
		vType = uintptr(regTypeExpandSZ)
	}
	byteLen := uintptr(len(utf16Val) * 2)
	r, _, _ = procRegSetValueExW.Call(
		hKey,
		nameAddr,
		0,
		vType,
		uintptr(unsafe.Pointer(&utf16Val[0])),
		byteLen,
	)
	runtime.KeepAlive(namePtr)
	runtime.KeepAlive(utf16Val)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func winRegDeleteHKCUValue(subKey, valueName string) error {
	subPtr, err := syscall.UTF16PtrFromString(subKey)
	if err != nil {
		return err
	}
	var hKey syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subPtr, 0, keySetValueAccess, &hKey); err != nil {
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		return err
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return err
	}
	r, _, _ := procRegDeleteValueW.Call(uintptr(hKey), uintptr(unsafe.Pointer(valPtr)))
	runtime.KeepAlive(valPtr)
	if r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(r)
	}
	return nil
}

func platformQueryUserEnv(name string) (string, bool) {
	if strings.TrimSpace(name) == "" {
		return "", false
	}
	return winRegQueryHKCUString("Environment", name)
}

func platformSetUserEnv(name, val string, expandSZ bool) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("环境变量名为空")
	}
	return winRegSetHKCUString("Environment", name, val, expandSZ)
}

func platformDeleteUserEnv(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("环境变量名为空")
	}
	return winRegDeleteHKCUValue("Environment", name)
}

// hiddenCmd 启动无黑框控制台子进程（设置 HideWindow + CREATE_NO_WINDOW）。
func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return c
}

// noConsoleCmd 仅禁止分配控制台窗口，不隐藏子进程自身弹出的 GUI 对话框。
func noConsoleCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
	}
	return c
}

// newConsoleCmd 以独立可见控制台窗口启动交互式命令行进程（CREATE_NEW_CONSOLE）。
func newConsoleCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNewConsole,
	}
	return c
}

func isRunning(name string) bool {
	out, err := hiddenCmd("tasklist", "/FI", "IMAGENAME eq "+name+".exe", "/NH").Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), strings.ToLower(name+".exe"))
}

func killAppProcess(name string) {
	_ = hiddenCmd("taskkill", "/IM", name+".exe", "/F").Run()
}

func hasThemeScheduledTask() bool {
	out, err := hiddenCmd("schtasks", "/Query", "/TN", "AntigravityThemeDaemon").Output()
	return err == nil && len(out) > 0
}

func deleteThemeScheduledTask() {
	_ = hiddenCmd("schtasks", "/Delete", "/TN", "AntigravityThemeDaemon", "/F").Run()
}

func appData() string { return os.Getenv("APPDATA") }

func antigravityResourcesDir(dir string) string {
	return filepath.Join(dir, "resources")
}

func antigravityLSPaths(dir string) (binDir, lsPath, origPath string) {
	binDir = filepath.Join(antigravityResourcesDir(dir), "bin")
	lsPath = filepath.Join(binDir, "language_server.exe")
	origPath = filepath.Join(binDir, "language_server.orig.exe")
	return
}

func isInstallDir(p string) bool {
	if p == "" {
		return false
	}
	_, lsPath, _ := antigravityLSPaths(p)
	return exists(filepath.Join(p, "Antigravity.exe")) && exists(lsPath)
}

func detectAntigravityInstallDir() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "antigravity"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Antigravity"),
		filepath.Join(os.Getenv("ProgramFiles"), "Antigravity"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Antigravity"),
	} {
		if isInstallDir(p) {
			return p
		}
	}
	if p := fromRegistry(); p != "" {
		return p
	}
	if p := fromShortcuts(); p != "" {
		return p
	}
	return ""
}

func fromRegistry() string {
	roots := []syscall.Handle{syscall.HKEY_CURRENT_USER, syscall.HKEY_LOCAL_MACHINE}
	baseSubKey, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Uninstall`)
	if err != nil {
		return ""
	}
	for _, root := range roots {
		var hUninstall syscall.Handle
		if err := syscall.RegOpenKeyEx(root, baseSubKey, 0, syscall.KEY_READ, &hUninstall); err != nil {
			continue
		}
		var idx uint32
		nameBuf := make([]uint16, 260)
		for {
			nameLen := uint32(len(nameBuf))
			if err := syscall.RegEnumKeyEx(hUninstall, idx, &nameBuf[0], &nameLen, nil, nil, nil, nil); err != nil {
				break
			}
			idx++
			subName := syscall.UTF16ToString(nameBuf[:nameLen])
			subPtr, err := syscall.UTF16PtrFromString(subName)
			if err != nil {
				continue
			}
			var hApp syscall.Handle
			if err := syscall.RegOpenKeyEx(hUninstall, subPtr, 0, syscall.KEY_QUERY_VALUE, &hApp); err != nil {
				continue
			}
			for _, valName := range []string{"InstallLocation", "DisplayIcon"} {
				vPtr, _ := syscall.UTF16PtrFromString(valName)
				var vType, vLen uint32
				if syscall.RegQueryValueEx(hApp, vPtr, nil, &vType, nil, &vLen) == nil && vLen > 0 && vLen < 4096 {
					vBuf := make([]uint16, (vLen/2)+1)
					if syscall.RegQueryValueEx(hApp, vPtr, nil, &vType, (*byte)(unsafe.Pointer(&vBuf[0])), &vLen) == nil {
						v := strings.Trim(strings.TrimSpace(syscall.UTF16ToString(vBuf)), "\"")
						if i := strings.Index(strings.ToLower(v), "antigravity.exe"); i > 0 {
							v = v[:i]
						}
						v = strings.TrimRight(v, `\`)
						if isInstallDir(v) {
							syscall.RegCloseKey(hApp)
							syscall.RegCloseKey(hUninstall)
							return v
						}
					}
				}
			}
			syscall.RegCloseKey(hApp)
		}
		syscall.RegCloseKey(hUninstall)
	}
	return ""
}

func fromShortcuts() string {
	dirs := []string{
		filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs"),
		filepath.Join(homeDir(), "Desktop"),
		filepath.Join(os.Getenv("PUBLIC"), "Desktop"),
	}
	var found string
	for _, root := range dirs {
		if strings.TrimSpace(root) == "" || !exists(root) {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || found != "" {
				return filepath.SkipDir
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".lnk") {
				return nil
			}
			exe := readWindowsShortcutTarget(p)
			if strings.HasSuffix(strings.ToLower(exe), "antigravity.exe") {
				if dir := filepath.Dir(exe); isInstallDir(dir) {
					found = dir
					return filepath.SkipAll
				}
			}
			return nil
		})
		if found != "" {
			return found
		}
	}
	return ""
}

func launchAntigravityApp(dir string) error {
	c := exec.Command(filepath.Join(dir, "Antigravity.exe"))
	c.Dir = dir
	return c.Start()
}

func resignAppIfNeeded(_ string) error { return nil }

func nodeBinName() string       { return "node.exe" }
func nodeArchiveSuffix() string { return "-win-x64.zip" }

func extraNodeCandidates() []string { return nil }

func extractNode22Archive(archivePath, destExe string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	var nodeFile *zip.File
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && strings.EqualFold(filepath.Base(f.Name), "node.exe") {
			nodeFile = f
			break
		}
	}
	if nodeFile == nil {
		return fmt.Errorf("压缩包内未找到 node.exe")
	}

	if err := os.MkdirAll(filepath.Dir(destExe), 0o755); err != nil {
		return err
	}
	rc, err := nodeFile.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	tmpExe := destExe + ".tmp"
	out, err := os.OpenFile(tmpExe, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		os.Remove(tmpExe)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmpExe)
		return err
	}
	return os.Rename(tmpExe, destExe)
}

func extraMagpieCandidates() []string {
	var candidates []string
	if !isRunningUnderGoTest() {
		candidates = append(candidates,
			`G:\magpie\magpie.com`,
			`G:\magpie\magpie.exe`,
		)
	}
	if lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); lad != "" {
		candidates = append(candidates,
			filepath.Join(lad, "magpie", "magpie.com"),
			filepath.Join(lad, "magpie", "magpie.exe"),
			filepath.Join(lad, "Programs", "magpie", "magpie.com"),
			filepath.Join(lad, "Programs", "magpie", "magpie.exe"),
		)
	}
	return candidates
}

func platformLocalAppDir(sub string) string {
	lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if lad == "" {
		return ""
	}
	return filepath.Join(lad, sub)
}

func officialManifestURL() string {
	return "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-x64-win.yml"
}
