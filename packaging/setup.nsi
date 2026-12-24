Unicode true
RequestExecutionLevel user
Name "WallLive"
OutFile "../dist/WallLive-${VERSION}-Setup-x64.exe"
InstallDir "$LOCALAPPDATA\Programs\WallLive"
SetCompressor /SOLID lzma
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\WallLive"
Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles
Section
  SetOutPath "$INSTDIR"
  File "../build/WallLive.exe"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\WallLive.lnk" "$INSTDIR\WallLive.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "WallLive"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\WallLive.exe"
SectionEnd
Section "Uninstall"
  ClearErrors
  Delete "$INSTDIR\WallLive.exe"
  IfErrors 0 +3
  MessageBox MB_OK "Close WallLive before uninstalling."
  Abort
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "WallLive"
  DeleteRegKey HKCU "${KEY}"
  Delete "$SMPROGRAMS\WallLive.lnk"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
