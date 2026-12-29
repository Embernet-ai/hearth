plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

fun prop(name: String, default: String = "") = (project.findProperty(name) as String?) ?: default

android {
    namespace = "ai.embernet.hearth"
    compileSdk = 36
    // The NDK the release workflow installs. AGP looks for exactly this folder to strip the native libraries and extract their symbols; with a different one it
    // packs them as they are and the bundle carries no symbols (Play: "you've not uploaded debug symbols"). CODEX/ANDROID-RELEASE.md section 1.
    ndkVersion = "27.2.12479018"

    defaultConfig {
        applicationId = "ai.embernet.hearth"
        minSdk = 28
        targetSdk = 36
        versionCode = prop("hearthVersionCode", "1").toInt()
        versionName = prop("hearthVersionName", "1.0.0")
    }

    buildFeatures { compose = true; buildConfig = true }

    buildTypes {
        // The release configuration (R8 on, not debuggable) signed with the debug key and allowed to reach a lab Hearth over plain http, so the build
        // that ships can be run against a real server. Never uploaded anywhere.
        create("releaseLab") {
            initWith(getByName("release"))
            matchingFallbacks += "release"
            signingConfig = signingConfigs.getByName("debug")
            // The emulator is x86_64 and a phone is not: the lab build carries the emulator's.
            ndk { abiFilters.clear(); abiFilters += setOf("x86_64") }
        }
        release {
            // Phones and tablets are arm: a build for the stores carries arm64 and 32 bit arm, which keeps the bundle and the APK to a size a phone downloads.
            ndk { abiFilters += setOf("arm64-v8a", "armeabi-v7a"); debugSymbolLevel = "FULL" }
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
    testOptions { unitTests.isReturnDefaultValues = true }
    lint {
        abortOnError = true
        disable += setOf("MissingTranslation", "ExtraTranslation", "GradleDependency", "NewerVersionAvailable", "IconLauncherShape", "UseKtx", "StaticFieldLeak")
    }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.ui:ui-tooling-preview")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.browser:browser:1.8.0")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    // LiveKit mobile SDK (Apache-2.0): the native meeting room. WebRTC is bundled, so it needs no Google services.
    implementation("io.livekit:livekit-android:2.32.0")
    // MapLibre Native for Android (BSD-2-Clause): the map on the Locations screen, drawn from our own tile server.
    implementation("org.maplibre.gl:android-sdk:11.13.5")
    // The shared PDF viewer, signer and scanner (halyard android/pdftools) and the Go half it writes through (pdfcpu, bound by gomobile).
    implementation(project(":pdftools"))
    implementation(files("libs/pdfcore.aar"))
    testImplementation("junit:junit:4.13.2")
    // Android's org.json is a stub in unit tests; this is the real one.
    testImplementation("org.json:json:20240303")
}
