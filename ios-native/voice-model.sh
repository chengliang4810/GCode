#!/bin/sh
set -eu
url=https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main
asset() {
    file="$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH/$1"
    if [ ! -f "$file" ] || [ "$(shasum -a 256 "$file" | cut -d ' ' -f 1)" != "$2" ]; then
        curl -fLsS --retry 3 "$url/$1" -o "$file"
        test "$(shasum -a 256 "$file" | cut -d ' ' -f 1)" = "$2" || { rm -f "$file"; exit 1; }
    fi
}
asset model.int8.onnx c71f0ce00bec95b07744e116345e33d8cbbe08cef896382cf907bf4b51a2cd51
asset tokens.txt f449eb28dc567533d7fa59be34e2abca8784f771850c78a47fb731a31429a1dc
