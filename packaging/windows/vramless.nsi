; The Windows installer of Vramless: for one person, without administrator rights.
; build.sh compiles it, with VERSION, NUMBER, SOURCE, ICON,
; OUT, and SLASH: the one of the paths where it runs.
Unicode true
ManifestDPIAware true
!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "taskbar.nsh"

!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Vramless"

Name "Vramless"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Vramless"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma
BrandingText "Vramless ${VERSION}"

VIProductVersion "${NUMBER}.0"
VIAddVersionKey "ProductName" "Vramless"
VIAddVersionKey "FileDescription" "Vramless setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Apache-2.0"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_FINISHPAGE_RUN "$INSTDIR\vramless-app.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Vramless"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Windows lets a running program be renamed, not replaced: the gateway of the old
; version goes on until the next start. One of an even older version can still run
; under the first name, so there is more than one.
!macro Aside FILE
  Delete "$INSTDIR\${FILE}.old*"
  ${For} $9 1 9
    ClearErrors
    Rename "$INSTDIR\${FILE}" "$INSTDIR\${FILE}.old$9"
    ${IfNot} ${Errors}
      ${ExitFor}
    ${EndIf}
  ${Next}
  ClearErrors
!macroend

Section
  SetOutPath "$INSTDIR"
  !insertmacro Aside "vramless.exe"
  !insertmacro Aside "vramless-app.exe"
  File "${SOURCE}${SLASH}vramless.exe"
  File "${SOURCE}${SLASH}vramless-app.exe"
  File "${SOURCE}${SLASH}LICENSE"
  SetOutPath "$INSTDIR\linux-amd64"
  File "${SOURCE}${SLASH}linux-amd64${SLASH}vramless-agent"
  SetOutPath "$INSTDIR"
  Delete "$INSTDIR\vramless.exe.old*"
  Delete "$INSTDIR\vramless-app.exe.old*"
  ClearErrors

  CreateShortcut "$SMPROGRAMS\Vramless.lnk" "$INSTDIR\vramless-app.exe"
  !insertmacro SameIcon "$SMPROGRAMS\Vramless.lnk"
  !insertmacro SameIcon "$APPDATA\Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar\Vramless.lnk"
  ExecWait '"$INSTDIR\vramless-app.exe" --installed'

  WriteUninstaller "$INSTDIR\uninstall.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "Vramless"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\vramless-app.exe"
  WriteRegStr HKCU "${KEY}" "Publisher" "momoElbn"
  WriteRegStr HKCU "${KEY}" "URLInfoAbout" "https://vramless.com"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${KEY}" "EstimatedSize" $0
SectionEnd

Function un.onInit
  ; What Vramless made in AWS isn't on this computer, and AWS goes on billing it.
  IfFileExists "$PROFILE\.vramless\stacks\*.*" 0 done
  MessageBox MB_OKCANCEL|MB_ICONINFORMATION "If your GPU is still set up, delete it from AWS first: open Vramless, then Settings, then Delete.$\r$\n$\r$\nUninstall Vramless now?" /SD IDOK IDOK done
  Abort
  done:
FunctionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\vramless-app.exe" --uninstalling'
  Delete "$SMPROGRAMS\Vramless.lnk"
  ; Only what the installer put there, never the folder with all that is in it.
  !insertmacro Aside "vramless.exe"
  !insertmacro Aside "vramless-app.exe"
  Delete "$INSTDIR\vramless.exe.old*"
  Delete "$INSTDIR\vramless-app.exe.old*"
  Delete "$INSTDIR\linux-amd64\vramless-agent"
  RMDir "$INSTDIR\linux-amd64"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${KEY}"
SectionEnd
