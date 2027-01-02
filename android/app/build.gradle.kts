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
        versionCode = 22
        versionName = "0.9.2"
        // GPL: the app says where its source is. Set by the GitHub build; a local one has no such page.
        val repo = System.getenv("GITHUB_REPOSITORY")
        buildConfigField("String", "SOURCE_URL", if (repo == null) "\"\"" else "\"https://github.com/$repo/tree/${System.getenv("GITHUB_SHA")}\"")
        ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") } // phones; x86_64 is only for the emulator
    }
    buildFeatures { buildConfig = true }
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
    implementation("com.journeyapps:zxing-android-embedded:4.3.0") // the QR scanner: open, needs no Google services
    implementation("com.google.zxing:core:3.5.3") // its decoder, newer than the scanner asks for: reads dense codes better
    implementation(files("libs/bridge.aar")) // gomobile bind of ../bridge: see android/README.md
}
