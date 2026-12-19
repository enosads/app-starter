package com.example.starter

import android.app.Application
import android.os.Build
import com.example.starter.data.AuthRepository
import com.example.starter.data.CrashReporter
import com.example.starter.data.FeatureFlags
import com.example.starter.data.Notifications
import com.example.starter.data.ReadCache
import com.example.starter.data.TokenStore
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/** Injeção manual: suficiente enquanto o grafo couber aqui. */
class StarterApplication : Application() {
    lateinit var repository: AuthRepository
        private set

    /** É aqui que o `Context` entra, e só aqui: o cache recebe um `File` para caber num teste de JVM. */
    lateinit var cache: ReadCache
        private set

    override fun onCreate() {
        super.onCreate()
        // Primeiro de tudo: o que vier abaixo também pode cair.
        val crashes = CrashReporter(
            File(filesDir, "crash.json"),
            "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})",
            "Android ${Build.VERSION.RELEASE}",
        )
        crashes.install()
        FeatureFlags.start(this)
        Notifications.createChannel(this)
        cache = ReadCache(File(cacheDir, "read-cache"))
        repository = AuthRepository(TokenStore(this), BuildConfig.API_BASE_URL)
        CoroutineScope(Dispatchers.IO).launch { crashes.sendPending(repository) }
    }
}
