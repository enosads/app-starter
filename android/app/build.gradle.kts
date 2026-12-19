import java.util.Properties

/** Uma chave de `local.properties` (fora do git) ou, na falta, do ambiente. */
fun secretProperty(name: String): String? {
    val file = rootProject.file("local.properties")
    val local = if (file.exists()) {
        Properties().apply { file.inputStream().use { load(it) } }.getProperty(name)
    } else {
        null
    }
    return (local ?: System.getenv(name))?.takeIf { it.isNotBlank() }
}

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// Notificações (ADR 14). Com o plugin e sem o arquivo, o build falha; por isso ele só entra junto
// do arquivo, que fica fora do git. O arquivo tem de listar também o pacote `.homolog`.
if (file("google-services.json").exists()) apply(plugin = "com.google.gms.google-services")

android {
    namespace = "com.example.starter"
    compileSdk {
        version = release(37) { minorApiLevel = 1 }
    }

    defaultConfig {
        applicationId = "com.example.starter"
        minSdk = 26
        // O `compileSdk` diz contra qual API o código compila; o `targetSdk` declara que o
        // app foi **verificado** sob as regras daquela versão. Subir é um PR à parte, com o
        // test notebook rodado no aparelho. Não apague a linha: sem ela o AGP 9 assume o
        // valor do `compileSdk`, em silêncio.
        targetSdk = 36
        // Só o build de envio passa os dois (`-PappBuild=437 -PappVersion=0.2.0`, a mesma
        // versão do iPhone: ADR 01). Não suba estes números à mão.
        versionCode = providers.gradleProperty("appBuild").orNull?.toInt() ?: 1
        versionName = providers.gradleProperty("appVersion").orNull ?: "0.1.0"
    }

    // A chave de upload do Play, sempre de fora do git. Sem as quatro o `release` compila
    // **sem assinatura**: o CI não tem segredo nenhum.
    val uploadStoreFile = secretProperty("UPLOAD_STORE_FILE")
    val uploadStorePassword = secretProperty("UPLOAD_STORE_PASSWORD")
    val uploadKeyAlias = secretProperty("UPLOAD_KEY_ALIAS")
    val uploadKeyPassword = secretProperty("UPLOAD_KEY_PASSWORD")
    val hasUploadKey = listOf(uploadStoreFile, uploadStorePassword, uploadKeyAlias, uploadKeyPassword)
        .all { it != null }
    if (hasUploadKey) {
        signingConfigs {
            create("upload") {
                storeFile = file(uploadStoreFile!!)
                storePassword = uploadStorePassword
                keyAlias = uploadKeyAlias
                keyPassword = uploadKeyPassword
            }
        }
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    buildTypes {
        debug {
            // 10.0.2.2 é o localhost da máquina, visto de dentro do emulador.
            buildConfigField("String", "API_BASE_URL", "\"http://10.0.2.2:8080\"")
            manifestPlaceholders["cleartext"] = "true"
            manifestPlaceholders["appName"] = "Starter"
        }
        // O ensaio (ADR 06): o mesmo app apontado para o homolog. O sufixo é o que deixa os
        // dois instalados ao mesmo tempo no aparelho de quem testa.
        create("homolog") {
            initWith(getByName("debug"))
            matchingFallbacks += "debug"
            applicationIdSuffix = ".homolog"
            versionNameSuffix = "-homolog"
            buildConfigField("String", "API_BASE_URL", "\"https://starter-homolog.fly.dev\"")
            manifestPlaceholders["cleartext"] = "false"
            manifestPlaceholders["appName"] = "Starter homolog"
        }
        release {
            buildConfigField("String", "API_BASE_URL", "\"https://starter-api.fly.dev\"")
            manifestPlaceholders["cleartext"] = "false"
            manifestPlaceholders["appName"] = "Starter"
            // O R8 tira o que ninguém usa. As bibliotecas trazem as próprias regras; as deste app
            // estão no `proguard-rules.pro`.
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (hasUploadKey) signingConfig = signingConfigs.getByName("upload")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

// Fora do `android { }`: com o Kotlin embutido do AGP 9 é o próprio AGP que registra a
// extensão `kotlin`, no escopo do projeto.
kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

// Os testes de paridade leem os fontes do backend e do iOS **em execução**. Declarados
// como entrada, uma mudança só lá invalida a tarefa; sem isto, o Gradle responde
// UP-TO-DATE com o relatório velho.
tasks.withType<Test>().configureEach {
    inputs.files(
        rootProject.fileTree("../backend/internal/api") { include("*.go") },
        rootProject.file("../ios/App/Sources/Core/Flags.swift"),
    ).withPathSensitivity(PathSensitivity.RELATIVE)
}

dependencies {
    implementation(platform(libs.compose.bom))
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.compose.ui)
    implementation(libs.compose.material3)
    implementation(libs.compose.material.icons.core)
    implementation(libs.retrofit)
    implementation(libs.retrofit.kotlinx.serialization)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.okhttp)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.credentials)
    implementation(libs.credentials.play.services)
    implementation(libs.googleid)
    implementation(platform(libs.firebase.bom))
    implementation(libs.firebase.messaging)
    testImplementation(libs.junit)
    testImplementation(libs.okhttp.mockwebserver)
    testImplementation(libs.kotlinx.coroutines.test)
}
