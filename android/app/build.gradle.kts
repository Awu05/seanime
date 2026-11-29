plugins {
    id("com.android.application")
}

// CI passes the release version (-PappVersionName=3.5.2 -PappVersionCode=3005002).
val appVersionName = providers.gradleProperty("appVersionName").getOrElse("0.1.0")
val appVersionCode = providers.gradleProperty("appVersionCode").map(String::toInt).getOrElse(1)

// Release signing, from environment variables so the keystore never lives in the repo.
// Without them, release builds are unsigned (fine for checking the build, not installable).
val releaseKeystore = providers.environmentVariable("ANDROID_KEYSTORE_PATH").orNull

// GitHub repository ("owner/name") whose releases the app checks for updates.
// CI passes the repository it runs in (-PupdateRepo=...). Builds without it
// (local builds, signed with a different key) have the updater turned off.
val updateRepo = providers.gradleProperty("updateRepo").getOrElse("")

android {
    namespace = "app.seanime.client"
    // core-ktx 1.19 needs compileSdk 37; Media3 1.11 needs 36.
    compileSdk = 37

    defaultConfig {
        applicationId = "app.seanime.client"
        minSdk = 26
        targetSdk = 36
        versionCode = appVersionCode
        versionName = appVersionName
        buildConfigField("String", "UPDATE_REPO", "\"$updateRepo\"")
    }

    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = providers.environmentVariable("ANDROID_KEYSTORE_PASSWORD").orNull
                keyAlias = providers.environmentVariable("ANDROID_KEY_ALIAS").orNull
                keyPassword = providers.environmentVariable("ANDROID_KEY_PASSWORD").orNull
            }
        }
    }

    buildTypes {
        release {
            if (releaseKeystore != null) signingConfig = signingConfigs.getByName("release")
            isMinifyEnabled = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
        debug {
            applicationIdSuffix = ".debug"
        }
    }

    // Kotlin's JVM target follows this.
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        viewBinding = true
        buildConfig = true
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.19.1")
    implementation("androidx.appcompat:appcompat:1.8.0")
    implementation("androidx.activity:activity-ktx:1.13.0")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.11.1")
    implementation("androidx.webkit:webkit:1.18.0")
    implementation("com.google.android.material:material:1.14.0")
    implementation("androidx.media3:media3-common:1.11.1")
    implementation("androidx.media3:media3-session:1.11.1")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")
}
