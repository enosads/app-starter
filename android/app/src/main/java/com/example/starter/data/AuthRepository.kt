package com.example.starter.data

import com.example.starter.R
import java.io.IOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.UnknownHostException
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import okhttp3.Authenticator
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.Route
import retrofit2.HttpException
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory

/** Erro cuja frase já foi escrita para a tela. */
class ApiException(
    val code: String,
    val text: UiText,
    /**
     * O pedido **não saiu do aparelho**. `SocketTimeoutException` fica de fora: dizer "sem
     * conexão" a quem está com sinal cheio é o app mentindo sobre o que sabe.
     */
    val offline: Boolean = false,
) : Exception("$code: $text")

/**
 * A renovação da sessão morreu **na rede**. Lançada de dentro do `Authenticator`: devolver
 * `null` ali entregaria ao chamador o 401 original, e falta de sinal viraria logout.
 */
class OfflineException(cause: Throwable) : IOException("the session renewal never left the device", cause)

/** O que muda na foto do perfil. */
sealed interface PhotoChange {
    data object Keep : PhotoChange
    data object Remove : PhotoChange
    class Replace(val jpeg: ByteArray) : PhotoChange
}

/** Anda pela cadeia de causas porque o OkHttp embrulha. */
internal fun Throwable.isOffline(): Boolean = generateSequence(this) { it.cause }.take(5).any {
    it is OfflineException || it is UnknownHostException || it is ConnectException || it is NoRouteToHostException
}

/**
 * Fala com a API: anexa o token, renova em 401 e é o **único** lugar que decide que a sessão
 * morreu (ADR 05).
 */
class AuthRepository(private val tokens: TokenVault, private val baseUrl: String) {
    private val json = Json { ignoreUnknownKeys = true }

    /**
     * A sessão morreu sem que ninguém tenha pedido. Sair pela porta não passa por aqui. O
     * lugar no buffer existe porque o aviso chega de uma linha de execução do OkHttp.
     */
    private val expirations = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val sessionDidExpire: SharedFlow<Unit> = expirations

    /** Apaga a credencial **e avisa**. O único caminho da morte involuntária. */
    private fun expireSession() {
        tokens.clear()
        expirations.tryEmit(Unit)
    }

    private val authInterceptor = Interceptor { chain ->
        val access = tokens.accessToken
        val request = chain.request()
        chain.proceed(if (access == null) request else request.withToken(access))
    }

    /** O OkHttp não manda o idioma sozinho, e é por ele que o servidor escolhe o da frase (ADR 11). */
    private val languageInterceptor = Interceptor { chain ->
        val language = Locale.getDefault().toLanguageTag()
        chain.proceed(chain.request().newBuilder().header("Accept-Language", language).build())
    }

    private fun Request.withToken(token: String) =
        newBuilder().header("Authorization", "Bearer $token").build()

    /** Em 401 de pedido que levou token, renova uma vez e repete. */
    private val refresher = object : Authenticator {
        override fun authenticate(route: Route?, response: Response): Request? {
            val used = response.request.header("Authorization")?.removePrefix("Bearer ")
            // Sem token no pedido não há sessão a renovar: é senha errada, ou visitante.
            if (used == null || response.priorResponse != null) return null
            // Serializado: duas renovações usariam o mesmo refresh token, e o servidor trata
            // o reuso como roubo. Quem esperou o lock aproveita o token do primeiro.
            val fresh = synchronized(this) {
                tokens.accessToken?.takeIf { it != used } ?: renew()
            }
            return fresh?.let { response.request.withToken(it) }
        }
    }

    private fun renew(): String? {
        val refresh = tokens.refreshToken
        if (refresh == null) {
            expireSession()
            return null
        }
        val response = try {
            refreshApi.refresh(RefreshRequest(refresh)).execute()
        } catch (e: IOException) {
            // Transitório: **não apaga o token**.
            throw OfflineException(e)
        } catch (e: RuntimeException) {
            // Corpo que não decodifica. Tem de sair daqui como `IOException`: qualquer outra
            // atravessa a linha de execução do OkHttp e derruba o app.
            throw IOException("the session renewal returned something unreadable", e)
        }
        if (response.code() == 401) {
            expireSession()
            return null
        }
        // 500 do banco, ou resposta que não se entende: transitório também.
        val session = response.body() ?: throw IOException("the renewal returned ${response.code()}")
        return try {
            tokens.store(session)
            session.accessToken
        } catch (_: TokenStoreException) {
            // A sessão nova veio e o aparelho não a guardou: o próximo pedido não a acharia.
            expireSession()
            null
        }
    }

    /** Síncrona porque o `Authenticator` é. */
    private interface RefreshApi {
        @retrofit2.http.POST("v1/auth/refresh")
        fun refresh(@retrofit2.http.Body body: RefreshRequest): retrofit2.Call<Session>
    }

    private fun retrofit(client: OkHttpClient) = Retrofit.Builder()
        .baseUrl(baseUrl.trimEnd('/') + "/")
        .client(client)
        .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
        .build()

    private val refreshApi = retrofit(OkHttpClient()).create(RefreshApi::class.java)

    private val api: Api = retrofit(
        OkHttpClient.Builder().addInterceptor(languageInterceptor).addInterceptor(authInterceptor).authenticator(refresher).build(),
    ).create(Api::class.java)

    val hasSession: Boolean get() = tokens.refreshToken != null

    /** Toda chamada passa por aqui: o que sai daqui é [ApiException], com frase pronta para a tela. */
    suspend fun <T> call(block: suspend Api.() -> T): T = try {
        val result = api.block()
        if (result is retrofit2.Response<*> && !result.isSuccessful) throw HttpException(result)
        result
    } catch (e: CancellationException) {
        throw e
    } catch (e: HttpException) {
        val problem = runCatching {
            json.decodeFromString<ApiProblem>(e.response()?.errorBody()?.string().orEmpty())
        }.getOrNull()
        // O número do status vai no código, para quem lê um relato, e nunca na frase.
        throw ApiException(problem?.code ?: "http_error_${e.code()}", problem?.screenPhrase ?: UiText.Resource(R.string.server_unreachable))
    } catch (e: Exception) {
        if (e.isOffline()) throw ApiException("offline", UiText.Resource(R.string.no_internet_connection), offline = true)
        throw ApiException("network", UiText.Resource(R.string.server_unreachable))
    }

    suspend fun signIn(email: String, password: String): User =
        enter(call { login(LoginRequest(email = email, password = password)) })

    suspend fun signInWithGoogle(idToken: String): User =
        enter(call { socialSignIn(SocialSignInRequest(provider = "google", idToken = idToken)) })

    suspend fun signUp(name: String, email: String, password: String): User =
        enter(call { register(RegisterRequest(name = name, email = email, password = password)) })

    private fun enter(session: Session): User {
        try {
            tokens.store(session)
        } catch (_: TokenStoreException) {
            throw ApiException("token_store", UiText.Resource(R.string.session_not_saved))
        }
        return session.user
    }

    suspend fun updateProfile(name: String, photo: PhotoChange): User {
        val key = when (photo) {
            PhotoChange.Keep -> null
            PhotoChange.Remove -> ""
            is PhotoChange.Replace -> uploadAvatar(photo.jpeg)
        }
        return call { updateProfile(ProfileRequest(name = name, photoKey = key)) }
    }

    /**
     * Os bytes vão direto para o armazenamento, com a URL que a API assinou, e por um cliente
     * **sem o interceptor do token**: lá ele não vale nada, e o endereço é de outra empresa.
     */
    private suspend fun uploadAvatar(jpeg: ByteArray): String {
        val file = UploadFile(contentType = "image/jpeg", size = jpeg.size.toLong())
        val upload = call { presignUpload(UploadRequest(purpose = "avatar", files = listOf(file))) }.uploads.first()
        val request = Request.Builder().url(upload.uploadUrl)
            .put(jpeg.toRequestBody("image/jpeg".toMediaType())).build()
        try {
            withContext(Dispatchers.IO) {
                storage.newCall(request).execute().use { if (!it.isSuccessful) throw IOException("storage: ${it.code}") }
            }
        } catch (e: IOException) {
            val text = if (e.isOffline()) R.string.no_internet_connection else R.string.server_unreachable
            throw ApiException("upload", UiText.Resource(text), offline = e.isOffline())
        }
        return upload.key
    }

    private val storage = OkHttpClient()

    /** Avisar o servidor é gentileza: sem rede, sai do mesmo jeito. */
    suspend fun signOut() {
        tokens.refreshToken?.let { token -> runCatching { call { logout(SignOutRequest(refreshToken = token, deviceToken = Notifications.deviceToken)) } } }
        tokens.clear()
    }

    /** Falhar aqui não é erro de tela: a próxima abertura repete. */
    suspend fun registerDevice(token: String) {
        runCatching { call { registerDevice(DeviceRequest(token = token, platform = "android")) } }
    }

    /** Apaga a credencial **sem avisar**: é a saída deliberada. */
    fun clearSession() = tokens.clear()

    suspend fun testNotebookUrl(): String =
        baseUrl.trimEnd('/') + "/app/tests/enter?code=" + call { testNotebookSignInCode() }.code
}
