#include "flutter_window.h"

#include <optional>
#include <shellapi.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include "resource.h"

#include "flutter/generated_plugin_registrant.h"

namespace {
constexpr UINT kTrayMessage = WM_APP + 72;
NOTIFYICONDATAW TrayData(HWND window) {
  NOTIFYICONDATAW data{};
  data.cbSize = sizeof(data);
  data.hWnd = window;
  data.uID = 1;
  data.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
  data.uCallbackMessage = kTrayMessage;
  data.hIcon = LoadIconW(GetModuleHandleW(nullptr), MAKEINTRESOURCEW(IDI_APP_ICON));
  wcscpy_s(data.szTip, L"WingDrive · 打开传输中心");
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
  flutter::MethodChannel<flutter::EncodableValue> tray(
      flutter_controller_->engine()->messenger(), "wingdrive/tray",
      &flutter::StandardMethodCodec::GetInstance());
  tray.SetMethodCallHandler([this](const auto& call, auto result) {
    if (call.method_name() == "complete" || call.method_name() == "failed") {
      if (!IsWindowVisible(GetHandle())) {
        auto data = TrayData(GetHandle());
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
    if (Shell_NotifyIconW(NIM_ADD, &data)) {
      ShowWindow(GetHandle(), SW_HIDE);
    } else {
      ShowWindow(GetHandle(), SW_MINIMIZE);
    }
    result->Success();
  });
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
  if (message == WM_DESTROY || message == kTrayMessage || message == taskbar_created) {
    if (message == kTrayMessage && lparam != WM_LBUTTONUP &&
        lparam != WM_RBUTTONUP && lparam != NIN_BALLOONUSERCLICK) return 0;
    auto data = TrayData(hwnd);
    Shell_NotifyIconW(NIM_DELETE, &data);
    if (message != WM_DESTROY) {
      if (!IsWindowVisible(hwnd)) ShowWindow(hwnd, SW_SHOW);
      if (message == kTrayMessage) SetForegroundWindow(hwnd);
      return 0;
    }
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
