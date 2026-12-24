import java.net.URI

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
    id("com.google.gms.google-services") version "4.4.4" apply false
}

if (file("google-services.json").isFile) {
    apply(plugin = "com.google.gms.google-services")
}

val debugPort = providers.gradleProperty("reveDebugPort").orElse("8080").get().toInt()
require(debugPort in 1..65535) { "reveDebugPort must be a valid port." }

val releaseApiUrl = providers.gradleProperty("reveApiUrl").orNull
if (releaseApiUrl != null) {
    val uri = URI(releaseApiUrl)
    require(uri.scheme == "https" && uri.host != null && uri.userInfo == null
        && uri.rawQuery == null && uri.rawFragment == null && uri.rawPath in listOf("", "/")) {
        "reveApiUrl must be an HTTPS origin."
    }
}

android {
    namespace = "com.revellc.reve"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.revellc.reve"
        minSdk = 26
        targetSdk = 36
        versionCode = 2
        versionName = "0.2.0"
        buildConfigField("String", "API_URL", "\"${releaseApiUrl?.trimEnd('/') ?: ""}\"")
    }
    buildTypes {
        debug {
            buildConfigField("String", "API_URL", "\"${releaseApiUrl?.trimEnd('/') ?: "http://10.0.2.2:$debugPort"}\"")
        }
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
kotlin {
    jvmToolchain(17)
}

dependencies {
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
    val cameraVersion = "1.4.2"
    implementation("androidx.media3:media3-exoplayer:1.8.0")
    implementation("androidx.media3:media3-ui:1.8.0")
    implementation("androidx.exifinterface:exifinterface:1.3.7")
    implementation("androidx.camera:camera-camera2:$cameraVersion")
    implementation("androidx.camera:camera-lifecycle:$cameraVersion")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    implementation("com.google.zxing:core:3.5.3")
    implementation("androidx.camera:camera-view:$cameraVersion")
    implementation("androidx.camera:camera-video:$cameraVersion")
    implementation(platform("androidx.compose:compose-bom:2025.11.00"))
    implementation("androidx.activity:activity-compose:1.11.0")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.9.4")
    implementation("androidx.work:work-runtime-ktx:2.10.5")
    implementation("com.google.firebase:firebase-messaging:25.1.3")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-play-services:1.10.2")
}

// A release without a workspace URL installs but cannot sign in.
val checkReleaseOrigin by tasks.registering {
    doLast {
        check(releaseApiUrl != null) { "Set -PreveApiUrl to the HTTPS workspace origin for release builds." }
    }
}
tasks.matching { it.name == "preReleaseBuild" }.configureEach {
    dependsOn(checkReleaseOrigin)
}
