import groovy.json.JsonSlurper
import java.net.URI
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.io.OutputStream
import java.security.DigestInputStream
import java.security.MessageDigest

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

// Downloads are task outputs outside the cleanable build directory. Only
// verified model files are copied into the generated Android assets.
abstract class SpeechAsset : DefaultTask() {
    @get:Input abstract val sourceUrl: Property<String>
    @get:Input abstract val sha256: Property<String>
    @get:OutputFile abstract val destination: RegularFileProperty

    private fun digest(file: File): String {
        val md = MessageDigest.getInstance("SHA-256")
        file.inputStream().use { DigestInputStream(it, md).copyTo(OutputStream.nullOutputStream()) }
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    @TaskAction fun fetch() {
        val dest = destination.get().asFile
        if (dest.isFile && digest(dest) == sha256.get()) return
        dest.parentFile.mkdirs()
        val part = File.createTempFile(dest.name, ".part", dest.parentFile)
        try {
            URI(sourceUrl.get()).toURL().openStream().use { input ->
                part.outputStream().use { input.copyTo(it) }
            }
            check(digest(part) == sha256.get()) { "Checksum mismatch for $dest" }
            Files.move(part.toPath(), dest.toPath(), StandardCopyOption.REPLACE_EXISTING)
        } finally {
            part.delete()
        }
    }
}

fun speechAsset(name: String, path: String, url: String, checksum: String) =
    tasks.register<SpeechAsset>(name) {
        sourceUrl.set(url)
        sha256.set(checksum)
        destination.set(layout.projectDirectory.file(path))
    }.flatMap { it.destination }

val runtimeName = "sherpa-onnx-static-link-onnxruntime-2.0.1.aar"
val asrRuntime = speechAsset("speechRuntime", "libs/$runtimeName",
    "https://github.com/k2-fsa/sherpa-onnx/releases/download/v2.0.1/$runtimeName",
    "07e042d97f3a6bd5b7fe74d4eef0513dc01a714b16c15a903250095aba43a575")
val modelURL = "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/"
val speechModel = speechAsset("speechModel", "libs/voice/model.int8.onnx", modelURL + "model.int8.onnx",
    "c71f0ce00bec95b07744e116345e33d8cbbe08cef896382cf907bf4b51a2cd51")
val speechTokens = speechAsset("speechTokens", "libs/voice/tokens.txt", modelURL + "tokens.txt",
    "f449eb28dc567533d7fa59be34e2abca8784f771850c78a47fb731a31429a1dc")
abstract class VoiceAssets : DefaultTask() {
    @get:InputFiles @get:PathSensitive(PathSensitivity.NAME_ONLY)
    abstract val modelFiles: ConfigurableFileCollection
    @get:OutputDirectory abstract val outputDirectory: DirectoryProperty
    @get:Inject abstract val files: FileSystemOperations

    @TaskAction fun prepare() {
        files.sync {
            from(modelFiles)
            into(outputDirectory)
        }
    }
}

androidComponents.onVariants { variant ->
    val assets = tasks.register<VoiceAssets>("prepare"+variant.name.replaceFirstChar { it.uppercase() }+"VoiceAssets") {
        modelFiles.from(speechModel, speechTokens)
    }
    variant.sources.assets?.addGeneratedSourceDirectory(assets, VoiceAssets::outputDirectory)
}

val product = JsonSlurper().parse(rootProject.file("../mygo.json")) as Map<*, *>
val repository = (product["updates"] as Map<*, *>)["github"]

android {
    androidResources.noCompress += "onnx"
    namespace = "dev.gcode.mobile"
    compileSdk = 36
    defaultConfig {
        applicationId = "dev.gcode.mobile"
        minSdk = 28
        ndk { abiFilters += "arm64-v8a" }
        targetSdk = 36
        versionName = providers.gradleProperty("versionName").getOrElse(product["version"].toString())
        buildConfigField("String", "REPOSITORY", "\"$repository\"")
        versionCode = providers.gradleProperty("versionCode").getOrElse("2").toInt()
    }
    buildFeatures { compose = true; buildConfig = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) } }
dependencies {
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20250517")
    implementation(files(asrRuntime))
    implementation("dev.chrisbanes.haze:haze:1.6.10")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:2.9.1")
    implementation("androidx.camera:camera-camera2:1.4.2")
    implementation("androidx.camera:camera-lifecycle:1.4.2")
    implementation("androidx.camera:camera-view:1.4.2")
    implementation("com.google.mlkit:barcode-scanning:17.3.0")
    implementation("org.commonmark:commonmark:0.24.0")
    implementation("org.commonmark:commonmark-ext-gfm-tables:0.24.0")
    implementation("org.commonmark:commonmark-ext-gfm-strikethrough:0.24.0")
    implementation("org.commonmark:commonmark-ext-task-list-items:0.24.0")
    implementation("org.commonmark:commonmark-ext-autolink:0.24.0")
    implementation("com.github.termux.termux-app:terminal-emulator:5dbc6ec29f:release@aar")
    implementation(files("libs/hostkit.aar"))
    implementation(platform("androidx.compose:compose-bom:2025.07.00"))
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.foundation:foundation")
}
