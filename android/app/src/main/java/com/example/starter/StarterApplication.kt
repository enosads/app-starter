package com.example.starter

import android.app.Application
import com.example.starter.data.AuthRepository
import com.example.starter.data.FeatureFlags
import com.example.starter.data.Notifications
import com.example.starter.data.ReadCache
import com.example.starter.data.TokenStore
import java.io.File

/** Injeção manual: suficiente enquanto o grafo couber aqui. */
class StarterApplication : Application() {
    lateinit var repository: AuthRepository
        private set

    /** É aqui que o `Context` entra, e só aqui: o cache recebe um `File` para caber num teste de JVM. */
    lateinit var cache: ReadCache
        private set

    override fun onCreate() {
        super.onCreate()
        FeatureFlags.start(this)
        Notifications.createChannel(this)
        cache = ReadCache(File(cacheDir, "read-cache"))
        repository = AuthRepository(TokenStore(this), BuildConfig.API_BASE_URL)
    }
}
