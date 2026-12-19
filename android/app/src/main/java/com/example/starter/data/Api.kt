package com.example.starter.data

import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.HTTP
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.PUT
import retrofit2.http.Path
import retrofit2.http.Query

// As duas marcas abaixo dizem o que a rota faz **sem sessão**; sem marca, exige login. São
// marcas de leitura: quem decide é o middleware da rota no backend, e o `PublicRoutesTest`
// confere cada uma contra ele, por reflexão.

/** O backend **não olha o token**. */
@Target(AnnotationTarget.FUNCTION)
@Retention(AnnotationRetention.RUNTIME)
annotation class OpenRoute

/** Responde sem sessão **e pode responder mais com ela** (`optionalAuth`), sem nunca dar 401. */
@Target(AnnotationTarget.FUNCTION)
@Retention(AnnotationRetention.RUNTIME)
annotation class OptionalSession

interface Api {
    @OpenRoute
    @GET("v1/app")
    suspend fun app(): AppInfo

    @OpenRoute
    @POST("v1/auth/register")
    suspend fun register(@Body body: RegisterRequest): Session

    @OpenRoute
    @POST("v1/auth/login")
    suspend fun login(@Body body: LoginRequest): Session

    @OpenRoute
    @POST("v1/auth/social")
    suspend fun socialSignIn(@Body body: SocialSignInRequest): Session

    @OpenRoute
    @POST("v1/auth/password/forgot")
    suspend fun forgotPassword(@Body body: EmailRequest): Response<Unit>

    @OpenRoute
    @POST("v1/auth/password/reset")
    suspend fun resetPassword(@Body body: ResetPasswordRequest): Response<Unit>

    @POST("v1/auth/logout")
    suspend fun logout(@Body body: SignOutRequest): Response<Unit>

    @GET("v1/me")
    suspend fun me(): User

    @PATCH("v1/me")
    suspend fun updateProfile(@Body body: ProfileRequest): User

    @POST("v1/media/presign")
    suspend fun presignUpload(@Body body: UploadRequest): UploadList

    /** Liga este aparelho à conta, para as notificações (ADR 14). */
    @PUT("v1/me/device")
    suspend fun registerDevice(@Body body: DeviceRequest): Response<Unit>

    @POST("v1/me/email/code")
    suspend fun sendEmailCode(): Response<Unit>

    @POST("v1/me/email/confirm")
    suspend fun confirmEmail(@Body body: EmailCodeRequest): User

    @PUT("v1/me/password")
    suspend fun changePassword(@Body body: ChangePasswordRequest): Response<Unit>

    @HTTP(method = "DELETE", path = "v1/me", hasBody = true)
    suspend fun deleteAccount(@Body body: PasswordRequest): Response<Unit>

    @OptionalSession
    @GET("v1/notes")
    suspend fun notes(@Query("cursor") cursor: String? = null): NotePage

    @POST("v1/notes")
    suspend fun createNote(@Body body: NoteRequest): Note

    @DELETE("v1/notes/{id}")
    suspend fun deleteNote(@Path("id") id: String): Response<Unit>

    @GET("v1/admin/users")
    suspend fun accounts(@Query("query") query: String, @Query("cursor") cursor: String? = null): AccountPage

    @PUT("v1/admin/users/{id}/roles/{role}")
    suspend fun grantRole(@Path("id") id: String, @Path("role") role: String): Account

    @DELETE("v1/admin/users/{id}/roles/{role}")
    suspend fun revokeRole(@Path("id") id: String, @Path("role") role: String): Account

    @GET("v1/admin/features")
    suspend fun features(): FeatureList

    @PUT("v1/features/{key}")
    suspend fun setFeature(@Path("key") key: String, @Body body: FeatureRequest): Response<Unit>

    @OpenRoute
    @POST("v1/crashes")
    suspend fun reportCrash(@Body body: CrashReport): Response<Unit>

    @GET("v1/admin/crashes")
    suspend fun crashes(): CrashList

    /** O código de uso único que leva ao test notebook (ADR 03). */
    @POST("v1/test-notebook/sign-in-code")
    suspend fun testNotebookSignInCode(): TestNotebookSignInCode
}
