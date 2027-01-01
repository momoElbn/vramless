; The window names itself "Vramless.App" for the taskbar (setAppUserModelID in
; internal/app/window_windows.go). A shortcut that doesn't say the same gets an
; icon of its own there, next to the window's.
!macro SameIcon FILE
  ${If} ${FileExists} "${FILE}"
    ; IPropertyStore, for writing. Its methods are numbered: Release 2, SetValue 6, Commit 7.
    System::Call 'shell32::SHGetPropertyStoreFromParsingName(w "${FILE}", p 0, i 2, g "{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}", *p 0 r0) i .r1'
    ${If} $1 = 0
      System::Call '*(&g16 "{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}", i 5) p .r1' ; System.AppUserModel.ID
      System::Call '*(&w32 "Vramless.App") p .r2'
      System::Call '*(&i2 31, &i2 0, &i2 0, &i2 0, p r2, p 0) p .r3' ; a PROPVARIANT: VT_LPWSTR
      System::Call '$0->6(p r1, p r3) i .r4'
      System::Call '$0->7() i .r4'
      System::Call '$0->2()'
      System::Free $1
      System::Free $2
      System::Free $3
    ${EndIf}
  ${EndIf}
!macroend
