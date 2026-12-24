# Parakeet worker

Persistent .NET 10 worker around the pinned ParakeetSharp submodule. The Windows build publishes it as a self-contained, single-file Windows executable and embeds that executable directly into the Go application; end users do not install .NET or a separate worker.

The worker downloads the official multilingual Parakeet TDT v3 checkpoint once, validates the upstream expected file size, keeps the model loaded, and accepts newline-delimited JSON transcription requests on stdin. Audio is supplied as 16 kHz mono WAV files written by the Go/WASAPI backend.

Inference runs on CPU on every supported Windows machine; no CUDA, Python, ONNX Runtime, BLAS, or native inference runtime is required. The Parakeet implementation uses SIMD paths when available and portable fallbacks otherwise. It currently does not use GPU acceleration.

Upstream submodule is pinned to commit 0021ad844af4ffb009cfaabe70da9ca3b0a3bc9d. Library license: Apache-2.0. Model license: NVIDIA CC-BY-4.0.
