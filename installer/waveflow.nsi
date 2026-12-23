; makensis -DVERSION=2.5 -DBUILD=24 -DEXE=path/WaveFlow.exe -DOUT=path/WaveFlow-Setup.exe waveflow.nsi
Unicode true
!include "MUI2.nsh"
!include "FileFunc.nsh"
Name "WaveFlow"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\WaveFlow"
InstallDirRegKey HKCU "Software\WaveFlow" "Dir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\WaveFlow"
VIProductVersion "${VERSION}.0.0"
VIAddVersionKey "ProductName" "WaveFlow"
VIAddVersionKey "FileDescription" "WaveFlow setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "WaveFlow"

!define MUI_ICON "..\app.ico"
!define MUI_UNICON "..\app.ico"
!define MUI_DIRECTORYPAGE_TEXT_TOP "WaveFlow installs just for you, so Windows won't ask for an admin password. If you already use WaveFlow, your data comes along."
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "WaveFlow is ready"
!define MUI_FINISHPAGE_TEXT "You'll find it on your desktop and in the Start menu."
!define MUI_FINISHPAGE_RUN "$INSTDIR\WaveFlow.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open WaveFlow"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "/oname=WaveFlow.exe" "${EXE}"
  DetailPrint "Closing WaveFlow and collecting your data"
  ExecWait '"$PLUGINSDIR\WaveFlow.exe" -prep "$INSTDIR"'
  SetOutPath "$INSTDIR"
  File "/oname=WaveFlow.exe" "${EXE}"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$DESKTOP\WaveFlow.lnk" "$INSTDIR\WaveFlow.exe"
  CreateShortcut "$SMPROGRAMS\WaveFlow.lnk" "$INSTDIR\WaveFlow.exe"
  WriteRegStr HKCU "Software\WaveFlow" "Dir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "WaveFlow"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\WaveFlow.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${UNINST}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/M=WaveFlow.exe /S=0K /G=0" $0 $1 $2
  WriteRegDWORD HKCU "${UNINST}" "EstimatedSize" $0
SectionEnd

; An update from inside the app runs silently, so open the app again.
Function .onInstSuccess
  IfSilent 0 +2
    Exec '"$INSTDIR\WaveFlow.exe"'
FunctionEnd

Section "Uninstall"
  ExecWait '"$INSTDIR\WaveFlow.exe" -close'
  Delete "$INSTDIR\WaveFlow.exe"
  Delete "$INSTDIR\Uninstall.exe"
  Delete "$DESKTOP\WaveFlow.lnk"
  Delete "$SMPROGRAMS\WaveFlow.lnk"
  Delete "$SMSTARTUP\UploadPlanner.vbs"
  DeleteRegKey HKCU "${UNINST}"
  DeleteRegKey HKCU "Software\WaveFlow"
  DeleteRegKey HKCU "Software\Classes\AppUserModelId\WaveFlow.App"
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your WaveFlow data (goals, uploads, notes and backups)? This can't be undone." /SD IDNO IDNO keep
  Delete "$INSTDIR\planner-*"
  Delete "$INSTDIR\google-*.json"
  Delete "$INSTDIR\overlay-pos.txt"
  RMDir /r "$INSTDIR\Backups"
  RMDir /r "$INSTDIR\Exports"
  keep:
  RMDir "$INSTDIR"
SectionEnd
