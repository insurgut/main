import java.security.MessageDigest

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}
android {
    namespace = "dev.lisurgut.main3"
    compileSdk = 37
    defaultConfig {
        applicationId = "dev.lisurgut.main3"
        minSdk = 26
        targetSdk = 35
        versionCode = 14
        versionName = "0.3.11"
    }
    buildFeatures { compose = true }
    buildTypes {
        debug {
            isDebuggable = false
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}
kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
        optIn.addAll(
            "androidx.compose.material3.ExperimentalMaterial3Api",
            "androidx.compose.material3.ExperimentalMaterial3ExpressiveApi",
            "androidx.compose.foundation.ExperimentalFoundationApi",
        )
    }
}
dependencies {
    implementation(platform("androidx.compose:compose-bom:2026.09.00"))
    implementation("androidx.activity:activity-compose:1.10.1")
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.animation:animation")
    implementation("androidx.compose.material3:material3:1.5.0")
    implementation("androidx.compose.material:material-icons-core:1.7.8")
    implementation("androidx.compose.material:material-icons-extended:1.7.8")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("com.google.crypto.tink:tink-android:1.24.0")
    implementation("org.jetbrains.kotlinx:kotlinx-collections-immutable:0.5.2")
}

val upstreamFontRoot = layout.buildDirectory.dir("generated/pingogramFont/res")
val preparePingogramFont by tasks.registering {
    val font = upstreamFontRoot.map { it.file("font/google_sans_flex.ttf") }
    outputs.file(font)
    doLast {
        val source = uri("https://raw.githubusercontent.com/kyra-labs/pingogram-android/5fdc6dfc8d19a695564015ca6982ab583ab5fc3b/core/ui/src/main/res/font/google_sans_flex.ttf")
        val connection = source.toURL().openConnection().apply {
            connectTimeout = 15_000
            readTimeout = 30_000
        }
        val bytes = connection.getInputStream().use { it.readNBytes(5 * 1024 * 1024) }
        val expected = "c6d53424121196b81de816b8daccf200e285dd506df43766db3d7e8cdf06ee30"
        val actual = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        check(actual == expected) { "Pingogram font checksum mismatch" }
        val destination = font.get().asFile
        destination.parentFile.mkdirs()
        destination.writeBytes(bytes)
    }
}
android.sourceSets.named("main") { res.srcDir(upstreamFontRoot.get().asFile) }
val upstreamNotices = layout.buildDirectory.dir("generated/pingogramNotices/assets")
val preparePingogramNotices = tasks.register<Copy>("preparePingogramNotices") {
    from(rootProject.file("LICENSE"), rootProject.file("THIRD_PARTY_NOTICES.md"))
    into(upstreamNotices.map { it.dir("licenses") })
}
android.sourceSets.named("main") { assets.srcDir(upstreamNotices.get().asFile) }
tasks.named("preBuild") { dependsOn(preparePingogramFont, preparePingogramNotices) }

