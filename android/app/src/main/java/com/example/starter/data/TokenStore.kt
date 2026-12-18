package com.example.starter.data

import android.content.Context
import android.content.SharedPreferences
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey

/** Gravação que falha calada é um app que parece logado com um token que não existe. */
class TokenStoreException : Exception("Não foi possível guardar sua sessão neste aparelho. Tente de novo.")

/** Onde a sessão mora. Interface para o teste rodar na JVM, sem Keystore. */
interface TokenVault {
    val accessToken: String?
    val refreshToken: String?

    /** Lança [TokenStoreException] se o aparelho recusar. */
    fun store(session: Session)

    /** Apagar **não** pode virar exceção: quem sai da conta precisa sair de qualquer jeito. */
    fun clear()
}

/** Os tokens, cifrados no armazenamento do app. */
class TokenStore(context: Context) : TokenVault {
    private val prefs: SharedPreferences = EncryptedSharedPreferences.create(
        context,
        "session_tokens",
        MasterKey.Builder(context).setKeyScheme(MasterKey.KeyScheme.AES256_GCM).build(),
        EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
        EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
    )

    override val accessToken: String? get() = prefs.getString("access_token", null)
    override val refreshToken: String? get() = prefs.getString("refresh_token", null)

    /** `commit()` e não `apply()`: o `apply()` não conta que falhou. */
    override fun store(session: Session) {
        val saved = prefs.edit()
            .putString("access_token", session.accessToken)
            .putString("refresh_token", session.refreshToken)
            .commit()
        if (!saved) throw TokenStoreException()
    }

    override fun clear() {
        prefs.edit().clear().commit()
    }
}
