#include <libvirtualhid/libvirtualhid.hpp>

#include <cstddef>
#include <cstdint>
#include <cstring>
#include <exception>
#include <memory>
#include <string>
#include <utility>

#if !defined(_WIN32)
#error This bridge is Windows-only.
#endif

#define VTT_EXPORT extern "C" __declspec(dllexport)
#define VTT_CALL __cdecl

namespace {

struct Session {
  std::unique_ptr<lvh::Runtime> runtime;
  std::unique_ptr<lvh::Keyboard> keyboard;
};

void write_error(char *buffer, std::size_t capacity, const std::string &message) noexcept {
  if (buffer == nullptr || capacity == 0) {
    return;
  }
  const auto count = message.size() < capacity - 1 ? message.size() : capacity - 1;
  if (count != 0) {
    std::memcpy(buffer, message.data(), count);
  }
  buffer[count] = '\0';
}

}  // namespace

VTT_EXPORT int VTT_CALL vtt_vhid_open(
  void **session_output,
  char *error_buffer,
  std::size_t error_capacity
) noexcept {
  if (session_output == nullptr) {
    write_error(error_buffer, error_capacity, "The session output pointer is null.");
    return 0;
  }
  *session_output = nullptr;

  try {
    auto session = std::make_unique<Session>();

    lvh::RuntimeOptions options;
    options.backend = lvh::BackendKind::platform_default;
    session->runtime = lvh::Runtime::create(std::move(options));
    if (!session->runtime) {
      write_error(error_buffer, error_capacity, "libvirtualhid could not create its runtime.");
      return 0;
    }

    const auto &capabilities = session->runtime->capabilities();
    if (!capabilities.supports_virtual_hid || !capabilities.supports_keyboard) {
      write_error(
        error_buffer,
        error_capacity,
        "The libvirtualhid Windows driver or broker is unavailable. Install the official driver package."
      );
      return 0;
    }

    auto created = session->runtime->create_keyboard();
    if (!created) {
      write_error(error_buffer, error_capacity, created.status.message());
      return 0;
    }

    // libvirtualhid may create a Win32 fallback keyboard if the virtual HID
    // path is unavailable. Reject it instead of silently injecting software
    // input while the user has selected Virtual HID.
    if (created.keyboard->device_nodes().empty()) {
      static_cast<void>(created.keyboard->close());
      write_error(
        error_buffer,
        error_capacity,
        "libvirtualhid created its Win32 fallback keyboard, not a HID device. Check driver installation and machine-license activation."
      );
      return 0;
    }

    session->keyboard = std::move(created.keyboard);
    *session_output = session.release();
    write_error(error_buffer, error_capacity, "");
    return 1;
  } catch (const std::exception &exception) {
    write_error(error_buffer, error_capacity, exception.what());
    return 0;
  } catch (...) {
    write_error(error_buffer, error_capacity, "Unknown exception while opening the libvirtualhid keyboard.");
    return 0;
  }
}

VTT_EXPORT int VTT_CALL vtt_vhid_submit(
  void *session_handle,
  std::uint16_t scan_code,
  int pressed,
  char *error_buffer,
  std::size_t error_capacity
) noexcept {
  if (session_handle == nullptr) {
    write_error(error_buffer, error_capacity, "The libvirtualhid session is null.");
    return 0;
  }

  try {
    auto *session = static_cast<Session *>(session_handle);
    if (!session->keyboard) {
      write_error(error_buffer, error_capacity, "The libvirtualhid keyboard is closed.");
      return 0;
    }

    lvh::KeyboardEvent event {};
    event.scan_code = scan_code;
    event.pressed = pressed != 0;
    event.extended = (scan_code & 0xFF00U) == 0xE000U || (scan_code & 0xFF00U) == 0xE100U;
    const auto status = session->keyboard->submit(event);
    if (!status.ok()) {
      write_error(error_buffer, error_capacity, status.message());
      return 0;
    }

    write_error(error_buffer, error_capacity, "");
    return 1;
  } catch (const std::exception &exception) {
    write_error(error_buffer, error_capacity, exception.what());
    return 0;
  } catch (...) {
    write_error(error_buffer, error_capacity, "Unknown exception while submitting a HID keyboard report.");
    return 0;
  }
}

VTT_EXPORT int VTT_CALL vtt_vhid_close(
  void *session_handle,
  char *error_buffer,
  std::size_t error_capacity
) noexcept {
  if (session_handle == nullptr) {
    write_error(error_buffer, error_capacity, "");
    return 1;
  }

  try {
    std::unique_ptr<Session> session(static_cast<Session *>(session_handle));
    if (session->keyboard) {
      const auto status = session->keyboard->close();
      if (!status.ok()) {
        write_error(error_buffer, error_capacity, status.message());
        return 0;
      }
    }
    write_error(error_buffer, error_capacity, "");
    return 1;
  } catch (const std::exception &exception) {
    write_error(error_buffer, error_capacity, exception.what());
    return 0;
  } catch (...) {
    write_error(error_buffer, error_capacity, "Unknown exception while closing the libvirtualhid keyboard.");
    return 0;
  }
}
