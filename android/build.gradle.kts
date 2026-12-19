plugins {
    alias(libs.plugins.android.application) apply false
    // Sem `kotlin-android`: o AGP 9 traz o Kotlin embutido (ver libs.versions.toml).
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
    // Aplicado no `:app` só quando existe o google-services.json (ADR 14).
    alias(libs.plugins.google.services) apply false
}
