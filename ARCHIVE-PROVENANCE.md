# Build provenance

RC.4 packages the Windows executable tested by the Windows CI job, transferred using a run-scoped artifact. BUILD.txt identifies the source commit and release job Go toolchain; selftest.json records the binary smoke test. SHA256.txt covers EXE; separate .sha256 covers ZIP. The release job compares the packaged binary to the tested artifact and verifies the archive before publishing. No binary tracked.
