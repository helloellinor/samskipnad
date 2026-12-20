// The gateway app: a spare Android phone that carries Samskipnad's
// texts (docs/sms-gateway.md). Platform views, one service, no
// Compose; OkHttp for the long poll, WorkManager as a watchdog.
plugins {
    id("com.android.application")
}

android {
    namespace = "samskipnad.sms"
    compileSdk = 36

    defaultConfig {
        // working name; the product name is not chosen yet
        applicationId = "samskipnad.sms"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1"
    }
    buildTypes {
        // signed with the debug key so a build installs over the
        // last one; real signing comes with a real release
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("debug")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlin {
        compilerOptions {
            jvmTarget.set(
                org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
        }
    }
    testOptions { unitTests.isReturnDefaultValues = true }
}

dependencies {
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("androidx.work:work-runtime:2.10.5")
    implementation(
        "org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")

    testImplementation("junit:junit:4.13.2")
    testImplementation("com.squareup.okhttp3:mockwebserver:4.12.0")
    // Android's org.json is a stub on the JVM; the real one for tests
    testImplementation("org.json:json:20250517")
}
