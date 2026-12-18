package com.example.starter.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Gravação que falha calada é um app que parece logado com um token que não existe. */
class TokenStoreException(cause: Throwable? = null) :
    Exception("Could not save your session on this device. Try again.", cause)

/** Onde a sessão mora. Interface para o teste rodar na JVM, sem Keystore. */
interface TokenVault {
    val accessToken: String?
    val refreshToken: String?

    /** Lança [TokenStoreException] se o aparelho recusar. */
    fun store(session: Session)

    /** Apagar **não** pode virar exceção: quem sai da conta precisa sair de qualquer jeito. */
    fun clear()
}

/**
 * Os tokens, cifrados com uma chave do Android Keystore, que não sai do aparelho.
 *
 * Direto no Keystore, e não pelo `EncryptedSharedPreferences`: o `androidx.security:security-crypto`
 * foi descontinuado.
 */
class TokenStore(context: Context) : TokenVault {
    private val prefs = context.getSharedPreferences("session", Context.MODE_PRIVATE)

    override val accessToken: String? get() = read("access_token")
    override val refreshToken: String? get() = read("refresh_token")

    /** `commit()` e não `apply()`: o `apply()` não conta que falhou. */
    override fun store(session: Session) {
        val saved = try {
            prefs.edit()
                .putString("access_token", TokenCipher.seal(key(), session.accessToken))
                .putString("refresh_token", TokenCipher.seal(key(), session.refreshToken))
                .commit()
        } catch (e: Exception) {
            // O Keystore é do fabricante, e falha de maneiras que nenhum tipo cobre.
            throw TokenStoreException(e)
        }
        if (!saved) throw TokenStoreException()
    }

    override fun clear() {
        prefs.edit().clear().commit()
    }

    /** Chave perdida (o sistema a apaga em alguns reparos) é o mesmo que não ter sessão. */
    private fun read(name: String): String? =
        prefs.getString(name, null)?.let { sealed -> runCatching { TokenCipher.open(key(), sealed) }.getOrNull() }

    private fun key(): SecretKey {
        val store = KeyStore.getInstance(PROVIDER).apply { load(null) }
        (store.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER).apply { init(spec) }.generateKey()
    }

    private companion object {
        const val PROVIDER = "AndroidKeyStore"
        const val ALIAS = "session_tokens"
    }
}

/** AES-GCM num texto só: `base64(iv ‖ cifrado)`. O GCM também recusa o que foi alterado. */
internal object TokenCipher {
    private const val TRANSFORMATION = "AES/GCM/NoPadding"
    private const val IV_BYTES = 12
    private const val TAG_BITS = 128

    /** O IV é sorteado pela própria cifra: o Keystore recusa um escolhido por nós. */
    fun seal(key: SecretKey, text: String): String {
        val cipher = Cipher.getInstance(TRANSFORMATION).apply { init(Cipher.ENCRYPT_MODE, key) }
        return Base64.getEncoder().encodeToString(cipher.iv + cipher.doFinal(text.toByteArray()))
    }

    fun open(key: SecretKey, sealed: String): String {
        val bytes = Base64.getDecoder().decode(sealed)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BITS, bytes, 0, IV_BYTES))
        return String(cipher.doFinal(bytes, IV_BYTES, bytes.size - IV_BYTES))
    }
}
