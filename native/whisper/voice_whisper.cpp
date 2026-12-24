#include "whisper.h"
#include "ggml-backend.h"

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <exception>
#include <memory>
#include <string>
#include <vector>

struct voice_whisper_context {
    whisper_context * context = nullptr;
    int threads = 4;
    std::string provider = "CPU";
};

static void write_text(char * output, int32_t capacity, const std::string & value) {
    if (output == nullptr || capacity <= 0) return;
    const size_t count = std::min(value.size(), static_cast<size_t>(capacity - 1));
    std::memcpy(output, value.data(), count);
    output[count] = '\0';
}

static void write_error(char * output, int32_t capacity, const char * message) {
    write_text(output, capacity, message == nullptr ? "Unknown native Whisper error" : message);
}

static whisper_context * load_whisper_model(const char * model_path, bool use_gpu) noexcept {
    try {
        whisper_context_params parameters = whisper_context_default_params();
        parameters.use_gpu = use_gpu;
        parameters.gpu_device = 0;
        return whisper_init_from_file_with_params(model_path, parameters);
    } catch (...) {
        return nullptr;
    }
}

extern "C" __declspec(dllexport) uintptr_t __cdecl voice_whisper_create(
    const char * model_path, const char * runtime_path, int32_t threads,
    char * provider_output, int32_t provider_capacity,
    char * error_output, int32_t error_capacity
) {
    if (model_path == nullptr || model_path[0] == '\0') {
        write_error(error_output, error_capacity, "Whisper model path is empty");
        return 0;
    }

    try {
        if (runtime_path != nullptr && runtime_path[0] != '\0') {
            try {
                ggml_backend_load_all_from_path(runtime_path);
            } catch (...) {
                // Vulkan is optional. A failed Vulkan backend must not block
                // the CPU recognizer from loading.
            }
        }

        auto result = std::make_unique<voice_whisper_context>();
        result->threads = std::max(1, std::min(threads, 16));

        // Do not infer GPU support from a DLL or registry entry alone. Probe a
        // real Vulkan device before asking Whisper to place model tensors on it.
        bool gpu_ready = false;
        std::string gpu_name;
        ggml_backend_reg_t vulkan = ggml_backend_reg_by_name("Vulkan");
        if (vulkan != nullptr) {
            const size_t device_count = ggml_backend_reg_dev_count(vulkan);
            for (size_t i = 0; i < device_count; ++i) {
                ggml_backend_dev_t device = ggml_backend_reg_dev_get(vulkan, i);
                if (device == nullptr) continue;

                const auto type = ggml_backend_dev_type(device);
                if (type != GGML_BACKEND_DEVICE_TYPE_GPU &&
                    type != GGML_BACKEND_DEVICE_TYPE_IGPU) {
                    continue;
                }

                try {
                    ggml_backend_t probe = ggml_backend_dev_init(device, nullptr);
                    if (probe == nullptr) continue;
                    ggml_backend_free(probe);

                    const char * name = ggml_backend_dev_name(device);
                    gpu_name = name == nullptr || name[0] == '\0' ? "Vulkan device" : name;
                    gpu_ready = true;
                    break;
                } catch (...) {
                    // Try another Vulkan GPU; if none initializes, use CPU.
                }
            }
        }

        if (gpu_ready) {
            result->context = load_whisper_model(model_path, true);
            if (result->context != nullptr) {
                result->provider = "Vulkan: " + gpu_name;
            }
        }

        if (result->context == nullptr) {
            result->context = load_whisper_model(model_path, false);
            result->provider = gpu_ready
                ? "CPU (Vulkan model initialization failed)"
                : "CPU (Vulkan device unavailable)";
        }

        if (result->context == nullptr) {
            write_error(error_output, error_capacity, "whisper.cpp could not load the model with either Vulkan or CPU");
            return 0;
        }

        write_text(provider_output, provider_capacity, result->provider);
        return reinterpret_cast<uintptr_t>(result.release());
    } catch (const std::exception & exception) {
        write_error(error_output, error_capacity, exception.what());
        return 0;
    } catch (...) {
        write_error(error_output, error_capacity, "Unknown exception while initializing whisper.cpp");
        return 0;
    }
}

extern "C" __declspec(dllexport) int32_t __cdecl voice_whisper_transcribe(
    uintptr_t handle, const float * samples, int32_t sample_count, const char * language,
    char * transcript_output, int32_t transcript_capacity,
    char * error_output, int32_t error_capacity
) {
    if (transcript_output != nullptr && transcript_capacity > 0) transcript_output[0] = '\0';
    auto * engine = reinterpret_cast<voice_whisper_context *>(handle);
    if (engine == nullptr || engine->context == nullptr) {
        write_error(error_output, error_capacity, "Whisper recognizer is not initialized");
        return -1;
    }
    if (samples == nullptr || sample_count <= 0) {
        write_error(error_output, error_capacity, "Whisper audio buffer is empty");
        return -1;
    }

    try {
        whisper_full_params parameters = whisper_full_default_params(WHISPER_SAMPLING_GREEDY);
        parameters.n_threads = engine->threads;
        parameters.no_context = true;
        parameters.n_max_text_ctx = 0;
        parameters.no_timestamps = true;
        parameters.single_segment = true;
        parameters.print_special = false;
        parameters.print_progress = false;
        parameters.print_realtime = false;
        parameters.print_timestamps = false;
        parameters.language = language == nullptr || language[0] == '\0' ? "hu" : language;
        parameters.detect_language = false;
        parameters.temperature = 0.0f;
        parameters.temperature_inc = 0.0f;
        parameters.greedy.best_of = 1;

        const int status = whisper_full(engine->context, parameters, samples, sample_count);
        if (status != 0) {
            write_error(error_output, error_capacity, "whisper.cpp failed to decode the recording");
            return status;
        }

        std::string transcript;
        const int segment_count = whisper_full_n_segments(engine->context);
        for (int i = 0; i < segment_count; ++i) {
            const char * segment = whisper_full_get_segment_text(engine->context, i);
            if (segment != nullptr) transcript += segment;
        }
        write_text(transcript_output, transcript_capacity, transcript);
        return 0;
    } catch (const std::exception & exception) {
        write_error(error_output, error_capacity, exception.what());
        return -1;
    } catch (...) {
        write_error(error_output, error_capacity, "Unknown exception while transcribing with whisper.cpp");
        return -1;
    }
}

// Run one complete, intentionally discarded inference immediately after
// loading the model. This triggers Vulkan pipeline creation, backend buffer
// allocation and encoder/decoder initialization before the first user phrase.
extern "C" __declspec(dllexport) int32_t __cdecl voice_whisper_warmup(
    uintptr_t handle, char * error_output, int32_t error_capacity
) {
    auto * engine = reinterpret_cast<voice_whisper_context *>(handle);
    if (engine == nullptr || engine->context == nullptr) {
        write_error(error_output, error_capacity, "Whisper recognizer is not initialized");
        return -1;
    }

    try {
        constexpr int sample_rate = 16000;
        constexpr int sample_count = sample_rate * 2;
        constexpr float pi = 3.14159265358979323846f;
        std::vector<float> samples(sample_count);

        // A quiet, deterministic speech-like signal makes the decoder execute
        // without recording the microphone or injecting any generated text.
        for (int i = 0; i < sample_count; ++i) {
            const float t = static_cast<float>(i) / sample_rate;
            const float envelope = 0.45f + 0.35f * std::sin(2.0f * pi * 3.7f * t);
            const float formants =
                std::sin(2.0f * pi * 135.0f * t) +
                0.42f * std::sin(2.0f * pi * 610.0f * t) +
                0.18f * std::sin(2.0f * pi * 1750.0f * t);
            samples[i] = 0.035f * envelope * formants;
        }

        whisper_full_params parameters = whisper_full_default_params(WHISPER_SAMPLING_GREEDY);
        parameters.n_threads = engine->threads;
        parameters.no_context = true;
        parameters.n_max_text_ctx = 0;
        parameters.no_timestamps = true;
        parameters.single_segment = true;
        parameters.print_special = false;
        parameters.print_progress = false;
        parameters.print_realtime = false;
        parameters.print_timestamps = false;
        parameters.language = "hu";
        parameters.detect_language = false;
        parameters.temperature = 0.0f;
        parameters.temperature_inc = 0.0f;
        parameters.entropy_thold = 100.0f;
        parameters.logprob_thold = -100.0f;
        parameters.no_speech_thold = 1.1f;
        parameters.max_tokens = 8;
        parameters.greedy.best_of = 1;

        const int status = whisper_full(engine->context, parameters, samples.data(), sample_count);
        if (status != 0) {
            write_error(error_output, error_capacity, "whisper.cpp failed during inference warm-up");
            return status;
        }

        // Deliberately do not read, log, or expose the generated segments.
        return 0;
    } catch (const std::exception & exception) {
        write_error(error_output, error_capacity, exception.what());
        return -1;
    } catch (...) {
        write_error(error_output, error_capacity, "Unknown exception during Whisper inference warm-up");
        return -1;
    }
}

extern "C" __declspec(dllexport) void __cdecl voice_whisper_free(uintptr_t handle) {
    auto * engine = reinterpret_cast<voice_whisper_context *>(handle);
    if (engine == nullptr) return;
    if (engine->context != nullptr) {
        whisper_free(engine->context);
        engine->context = nullptr;
    }
    delete engine;
}
