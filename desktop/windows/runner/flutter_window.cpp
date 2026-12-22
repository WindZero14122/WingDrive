#include "flutter_window.h"

#include <optional>
#include <shellapi.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include "resource.h"
#include "integration.h"

#include "flutter/generated_plugin_registrant.h"

namespace {
constexpr UINT kTrayMessage = WM_APP + 72;
constexpr UINT kOpenWindow = 1;
constexpr UINT kOpenTransfers = 2;
constexpr UINT kExit = 3;
NOTIFYICONDATAW TrayData(HWND window) {
  NOTIFYICONDATAW data{};
  data.cbSize = sizeof(data);
  data.hWnd = window;
  data.uID = 1;
  data.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
  data.uCallbackMessage = kTrayMessage;
  data.hIcon = LoadIconW(GetModuleHandleW(nullptr), MAKEINTRESOURCEW(IDI_APP_ICON));
  wcscpy_s(data.szTip, L"WingDrive");
  return data;
}
}

FlutterWindow::FlutterWindow(const flutter::DartProject& project)
    : project_(project) {}

FlutterWindow::~FlutterWindow() {}

bool FlutterWindow::OnCreate() {
  if (!Win32Window::OnCreate()) {
    return false;
  }

  RECT frame = GetClientArea();

  // The size here must match the window dimensions to avoid unnecessary surface
  // creation / destruction in the startup path.
  flutter_controller_ = std::make_unique<flutter::FlutterViewController>(
      frame.right - frame.left, frame.bottom - frame.top, project_);
  // Ensure that basic setup of the controller was successful.
  if (!flutter_controller_->engine() || !flutter_controller_->view()) {
    return false;
  }
  RegisterPlugins(flutter_controller_->engine());
  flutter::MethodChannel<flutter::EncodableValue> system(
      flutter_controller_->engine()->messenger(), "wingdrive/integration",
      &flutter::StandardMethodCodec::GetInstance());
  system.SetMethodCallHandler([this](const auto& call, auto result) {
    if (call.method_name() == "openOfficialCloud") {
      // Constant destination only; never pass desktop credentials or QR data.
      const auto handle = ShellExecuteW(GetHandle(), L"open", L"https://cloud.189.cn/",
                                        nullptr, nullptr, SW_SHOWNORMAL);
      result->Success(flutter::EncodableValue(reinterpret_cast<INT_PTR>(handle) > 32));
      return;
    }
    if (call.method_name() == "next") {
      if (uploads_.empty()) { result->Success(); return; }
      result->Success(flutter::EncodableValue(uploads_.front()));
      uploads_.pop_front();
      return;
    }
    if (call.method_name() != "startup" && call.method_name() != "menu") {
      result->NotImplemented(); return;
    }
    const bool* enable = call.arguments() ? std::get_if<bool>(call.arguments()) : nullptr;
    int state = integration::Setting(HKEY_CURRENT_USER, integration::Executable(),
        call.method_name() == "startup", enable ? (*enable ? 1 : 0) : -1);
    result->Success(flutter::EncodableValue(state));
  });
  flutter::MethodChannel<flutter::EncodableValue> tray(
      flutter_controller_->engine()->messenger(), "wingdrive/tray",
      &flutter::StandardMethodCodec::GetInstance());
  tray.SetMethodCallHandler([this](const auto& call, auto result) {
    if (call.method_name() == "complete" || call.method_name() == "failed") {
      if (!IsWindowVisible(GetHandle()) || IsIconic(GetHandle())) {
        auto data = TrayData(GetHandle());
        if (!tray_icon_) tray_icon_ = Shell_NotifyIconW(NIM_ADD, &data) != FALSE;
        data.uFlags = NIF_INFO;
        data.dwInfoFlags = call.method_name() == "failed" ? NIIF_WARNING : NIIF_INFO;
        wcscpy_s(data.szInfoTitle, L"WingDrive");
        wcscpy_s(data.szInfo, call.method_name() == "failed"
            ? L"有任务需要处理，请打开传输中心查看。" : L"本次传输已完成。");
        Shell_NotifyIconW(NIM_MODIFY, &data);
      }
      result->Success();
      return;
    }
    if (call.method_name() != "hide") { result->NotImplemented(); return; }
    auto data = TrayData(GetHandle());
    if (!tray_icon_) tray_icon_ = Shell_NotifyIconW(NIM_ADD, &data) != FALSE;
    ShowWindow(GetHandle(), tray_icon_ ? SW_HIDE : SW_MINIMIZE);
    result->Success();
  });
  auto data = TrayData(GetHandle());
  tray_icon_ = Shell_NotifyIconW(NIM_ADD, &data) != FALSE;
  SetChildContent(flutter_controller_->view()->GetNativeWindow());

  flutter_controller_->engine()->SetNextFrameCallback([&]() {
    this->Show();
  });

  // Flutter can complete the first frame before the "show window" callback is
  // registered. The following call ensures a frame is pending to ensure the
  // window is shown. It is a no-op if the first frame hasn't completed yet.
  flutter_controller_->ForceRedraw();

  return true;
}

void FlutterWindow::OnDestroy() {
  if (flutter_controller_) {
    flutter_controller_ = nullptr;
  }

  Win32Window::OnDestroy();
}

LRESULT
FlutterWindow::MessageHandler(HWND hwnd, UINT const message,
                              WPARAM const wparam,
                              LPARAM const lparam) noexcept {
  static const UINT taskbar_created = RegisterWindowMessageW(L"TaskbarCreated");
  if (message == WM_COPYDATA) {
    auto packet = reinterpret_cast<const COPYDATASTRUCT*>(lparam);
    if (!packet || packet->dwData != integration::upload_id || !packet->lpData ||
        !packet->cbData || packet->cbData > 131072 || uploads_.size() >= 16 ||
        memchr(packet->lpData, 0, packet->cbData) ||
        !MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS,
            static_cast<const char*>(packet->lpData), static_cast<int>(packet->cbData), nullptr, 0)) return 0;
    uploads_.emplace_back(static_cast<const char*>(packet->lpData), packet->cbData);
    if (IsIconic(hwnd)) ShowWindow(hwnd, SW_RESTORE);
    PostMessageW(hwnd, kTrayMessage, 0, WM_LBUTTONUP);
    return 1;
  }
  if (message == WM_DESTROY || message == taskbar_created) {
    auto data = TrayData(hwnd);
    if (message == WM_DESTROY) {
      if (tray_icon_) Shell_NotifyIconW(NIM_DELETE, &data);
      tray_icon_ = false;
    } else {
      tray_icon_ = Shell_NotifyIconW(NIM_ADD, &data) != FALSE;
      // Don't strand a hidden window if Explorer cannot recreate its icon.
      if (!tray_icon_ && !IsWindowVisible(hwnd)) ShowWindow(hwnd, SW_MINIMIZE);
      return 0;
    }
  }
  if (message == kTrayMessage) {
    unsigned command = 0;
    if (lparam == WM_LBUTTONUP) command = kOpenWindow;
    if (lparam == NIN_BALLOONUSERCLICK) command = kOpenTransfers;
    if (lparam == WM_RBUTTONUP) {
      POINT cursor{};
      if (!GetCursorPos(&cursor)) return 0;
      HMENU menu = CreatePopupMenu();
      if (!menu) return 0;
      AppendMenuW(menu, MF_STRING, kOpenWindow, L"打开 WingDrive");
      AppendMenuW(menu, MF_STRING, kOpenTransfers, L"传输中心");
      AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
      AppendMenuW(menu, MF_STRING, kExit, L"退出");
      SetForegroundWindow(hwnd);
      command = TrackPopupMenu(menu, TPM_RIGHTBUTTON | TPM_RETURNCMD | TPM_NONOTIFY,
                               cursor.x, cursor.y, 0, hwnd, nullptr);
      DestroyMenu(menu);
      PostMessageW(hwnd, WM_NULL, 0, 0);
    }
    if (command != 0) {
      ShowWindow(hwnd, IsIconic(hwnd) ? SW_RESTORE : SW_SHOW);
      SetForegroundWindow(hwnd);
      if (command != kOpenWindow && flutter_controller_) {
        flutter::MethodChannel<flutter::EncodableValue> tray(
            flutter_controller_->engine()->messenger(), "wingdrive/tray",
            &flutter::StandardMethodCodec::GetInstance());
        tray.InvokeMethod(command == kExit ? "exit" : "openTransfers", nullptr);
      }
    }
    return 0;
  }
  // Give Flutter, including plugins, an opportunity to handle window messages.
  if (flutter_controller_) {
    std::optional<LRESULT> result =
        flutter_controller_->HandleTopLevelWindowProc(hwnd, message, wparam,
                                                      lparam);
    if (result) {
      return *result;
    }
  }

  switch (message) {
    case WM_FONTCHANGE:
      flutter_controller_->engine()->ReloadSystemFonts();
      break;
  }

  return Win32Window::MessageHandler(hwnd, message, wparam, lparam);
}
