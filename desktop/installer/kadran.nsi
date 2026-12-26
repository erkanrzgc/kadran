; Kadran-Setup.exe (K-173). Yalnız bu kullanıcıya kurar, yönetici izni istemez.
;
; scripts/dist.ts derler ve şunları verir: STAGE (Kadran.exe ile bildirimin
; dizini), OUT, VERSION (metin), NUMERIC (dört sayı), SIZE_KB.
; Çıktı belirlenimcidir: dosya zamanları yazılmaz (SetDateSave off).
Unicode true
SetCompressor /SOLID lzma
SetDateSave off
RequestExecutionLevel user
ManifestDPIAware true

!include MUI2.nsh
!include LogicLib.nsh
!include WinVer.nsh
!include x64.nsh

; CLI %LOCALAPPDATA%\Programs\kadran'da (scripts/get-kadran.ps1) ve Windows
; büyük/küçük harf ayırmıyor: "Kadran" aynı dizin olurdu.
!define DIR "KadranDesktop"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KadranDesktop"
!define EXIT_FAILED 2

Name "Kadran"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\${DIR}"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"
BrandingText "Kadran ${VERSION}"

VIProductVersion "${NUMERIC}"
VIFileVersion "${NUMERIC}"
VIAddVersionKey "ProductName" "Kadran"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Kadran Setup"
VIAddVersionKey "CompanyName" "Kadran"
VIAddVersionKey "LegalCopyright" "Copyright 2026 erkanrzgc"

!define MUI_ICON "..\assets\kadran.ico"
!define MUI_UNICON "..\assets\kadran.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "..\assets\installer-side.bmp"
!define MUI_WELCOMEPAGE_TITLE "Install Kadran ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "This installs the Kadran desktop app for your Windows account only. It needs no administrator rights.$\r$\n$\r$\nIf Kadran is open, close it first.$\r$\n$\r$\nClick Install to continue."
!define MUI_FINISHPAGE_RUN "$INSTDIR\Kadran.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Run Kadran"
!define MUI_UNCONFIRMPAGE_TEXT_TOP "This removes the Kadran desktop app. Your saved servers, settings and SSH keys stay on this computer."

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Çalışan bir .exe yazmak için açılamaz. Sessiz kipte soru sorulamaz: hiçbir
; şey değiştirmeden sıfırdan farklı çıkılır. Denetim olmadan NSIS dosyayı
; atlayıp 0 veriyordu (ölçüldü). Kaldırıcı kendini %TEMP%'e kopyalayıp oradan
; koşar ve ilk süreç hep 0 döner: kodu yalnız `_?=<dizin>` ile görülür.
!macro REQUIRE_CLOSED
  ${Do}
    ${IfNot} ${FileExists} "$INSTDIR\Kadran.exe"
      ${Break}
    ${EndIf}
    ClearErrors
    FileOpen $0 "$INSTDIR\Kadran.exe" a
    ${IfNot} ${Errors}
      FileClose $0
      ${Break}
    ${EndIf}
    ${If} ${Silent}
    ${OrIf} ${Cmd} `MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Kadran is still open. Close it, then click Retry." IDCANCEL`
      SetErrorLevel ${EXIT_FAILED}
      Quit
    ${EndIf}
  ${Loop}
!macroend

!macro FAIL_IF_ERRORS TEXT
  ${If} ${Errors}
    Delete "$INSTDIR\Kadran.exe.new"
    MessageBox MB_OK|MB_ICONSTOP "${TEXT}" /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_OK|MB_ICONSTOP "Kadran needs 64-bit Windows 10 or newer." /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
  ; /D= ile verilmiş olabilir: kurulum CLI'ın kadran.exe'sini ezerdi.
  ${If} $INSTDIR == "$LOCALAPPDATA\Programs\kadran"
    MessageBox MB_OK|MB_ICONSTOP "$INSTDIR belongs to the Kadran CLI. Choose another directory." /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
FunctionEnd

Section
  !insertmacro REQUIRE_CLOSED

  ; Yeni ikili önce yanına açılır, eskisi adı değiştirilip bekletilir: hangi
  ; adım düşerse düşsün kurulu sürüm yerinde kalır.
  ClearErrors
  SetOutPath "$INSTDIR"
  SetOverwrite try
  File "/oname=Kadran.exe.new" "${STAGE}\Kadran.exe"
  !insertmacro FAIL_IF_ERRORS "Could not write to $INSTDIR. Nothing was changed."
  ${If} ${FileExists} "$INSTDIR\Kadran.exe"
    Delete "$INSTDIR\Kadran.exe.old"
    ClearErrors
    Rename "$INSTDIR\Kadran.exe" "$INSTDIR\Kadran.exe.old"
    !insertmacro FAIL_IF_ERRORS "Could not replace Kadran.exe. The old version is still installed."
  ${EndIf}
  Rename "$INSTDIR\Kadran.exe.new" "$INSTDIR\Kadran.exe"
  ${If} ${Errors}
    Rename "$INSTDIR\Kadran.exe.old" "$INSTDIR\Kadran.exe"
    SetErrors
  ${EndIf}
  !insertmacro FAIL_IF_ERRORS "Could not install Kadran.exe. Run the setup again."
  Delete "$INSTDIR\Kadran.exe.old"
  ClearErrors

  File "${STAGE}\THIRD_PARTY_NOTICES.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Kadran.lnk" "$INSTDIR\Kadran.exe"

  WriteRegStr HKCU "${KEY}" "DisplayName" "Kadran"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "Publisher" "Kadran"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\Kadran.exe"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${KEY}" "EstimatedSize" ${SIZE_KB}
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  !insertmacro FAIL_IF_ERRORS "Kadran was copied, but the setup could not finish. Run it again."
SectionEnd

; Yalnız kurulan dosyalar, tek tek. RMDir'in /r'si YOK: dizinde kullanıcının
; bir dosyası varsa dizin kalır.
Section Uninstall
  !insertmacro REQUIRE_CLOSED
  ClearErrors
  Delete "$INSTDIR\Kadran.exe"
  ${If} ${FileExists} "$INSTDIR\Kadran.exe"
    SetErrors
  ${Else}
    ClearErrors
  ${EndIf}
  !insertmacro FAIL_IF_ERRORS "Could not remove Kadran.exe. Nothing was removed."
  Delete "$INSTDIR\Kadran.exe.new"
  Delete "$INSTDIR\Kadran.exe.old"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Kadran.lnk"
  DeleteRegKey HKCU "${KEY}"
SectionEnd
