plugins {
    id("com.android.application") version "8.5.2"
    id("org.jetbrains.kotlin.android") version "1.9.24"
}

android {
    namespace = "io.github.kevinjake.bills"
    compileSdk = 34

    defaultConfig {
        applicationId = "io.github.kevinjake.bills"
        minSdk = 29
        targetSdk = 34
        versionCode = 1
        versionName = "0.1.0-rc1"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation("androidx.work:work-runtime:2.9.1")
    testImplementation("junit:junit:4.13.2")
    // Android has its own copy of this one; the JVM the tests run on does not.
    testImplementation("org.json:json:20240303")
}
