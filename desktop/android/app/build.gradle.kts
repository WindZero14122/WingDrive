plugins {
    id("com.android.application")
    id("dev.flutter.flutter-gradle-plugin")
}
android {
    namespace = "dev.wingdrive.mobile"
    compileSdk = 36
    ndkVersion = "27.0.12077973"
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    defaultConfig {
        applicationId = "dev.wingdrive.mobile"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
        ndk { abiFilters.add("arm64-v8a") }
    }
    sourceSets["main"].jniLibs.srcDir("../../../.work/mobile/jniLibs")
    packaging.jniLibs {
        useLegacyPackaging = true
        keepDebugSymbols.add("**/libwingcore.so")
    }
    buildTypes.getByName("release") {
        signingConfig = signingConfigs.getByName("debug")
        isMinifyEnabled = false
        isShrinkResources = false
    }
}
flutter { source = "../.." }
