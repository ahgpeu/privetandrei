plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "app.privetandrei"
    compileSdk = 36
    defaultConfig {
        applicationId = "app.privetandrei"
        minSdk = 24
        targetSdk = 36
        versionCode = 2
        versionName = "0.2"
        ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") } // phones; x86_64 is only for the emulator
    }
    androidResources { localeFilters += listOf("ru", "en") }
    buildTypes {
        release { // what is given to people: shrunk, not debuggable
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
            signingConfig = signingConfigs.getByName("debug") // the key of the builds already installed: updates go over them
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    packaging { jniLibs { useLegacyPackaging = true } }
}

kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) } }

dependencies {
    implementation("com.google.android.material:material:1.13.0")
    implementation("androidx.activity:activity-ktx:1.11.0")
    implementation(files("libs/bridge.aar")) // gomobile bind of ../bridge: see android/README.md
}
