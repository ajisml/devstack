; Installer Inno Setup 6 (opsional).
; Build: iscc devstack.iss  ->  Output\DevStack-Setup.exe
; Installer hanya menaruh devstack.exe + README; komponen Apache/PHP/MySQL/
; phpMyAdmin diunduh saat pengguna menjalankan "devstack setup".

#define AppName "DevStack"
#define AppVersion "0.1.3"

[Setup]
AppId={{8F3A2C41-6B7E-4D2A-9C15-1234567890AB}
AppName={#AppName}
AppVersion={#AppVersion}
DefaultDirName=C:\DevStack
DisableDirPage=no
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
OutputBaseFilename=DevStack-Setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Files]
Source: "devstack.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "README.md"; DestDir: "{app}"; Flags: ignoreversion

[Run]
Filename: "{app}\devstack.exe"; Parameters: "install --dir ""{app}"""; \
  Description: "Daftarkan PATH dan environment DevStack"; Flags: runhidden waituntilterminated
Filename: "{app}\devstack.exe"; Parameters: "setup"; \
  Description: "Unduh Apache + PHP + MySQL + phpMyAdmin sekarang (butuh internet)"; \
  Flags: postinstall skipifsilent
