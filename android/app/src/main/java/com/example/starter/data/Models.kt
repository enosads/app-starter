package com.example.starter.data

import java.time.OffsetDateTime
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

object OffsetDateTimeSerializer : KSerializer<OffsetDateTime> {
    override val descriptor = PrimitiveSerialDescriptor("OffsetDateTime", PrimitiveKind.STRING)
    override fun serialize(encoder: Encoder, value: OffsetDateTime) = encoder.encodeString(value.toString())
    override fun deserialize(decoder: Decoder): OffsetDateTime = OffsetDateTime.parse(decoder.decodeString())
}

/**
 * As permissões (ADR 04). [ADMIN] contém as demais. O `RoleParityTest` confere esta lista
 * com o `parseRole` do backend.
 */
enum class Role(val wire: String) {
    ADMIN("admin"),
    PUBLISH("publish"),
    TESTS("tests"),
}

@Serializable
data class User(
    val id: String,
    val name: String,
    val email: String,
    /** Texto cru: permissão nova no servidor não pode derrubar a leitura da conta num app antigo. */
    val roles: List<String> = emptyList(),
) {
    fun can(role: Role): Boolean = role.wire in roles || Role.ADMIN.wire in roles
}

@Serializable
data class Session(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    val user: User,
)

@Serializable
data class AppInfo(val features: Map<String, Boolean> = emptyMap())

@Serializable
data class Note(
    val id: String,
    val title: String,
    val body: String = "",
    @SerialName("created_at")
    @Serializable(with = OffsetDateTimeSerializer::class)
    val createdAt: OffsetDateTime,
)

@Serializable
data class NotePage(
    val notes: List<Note>,
    @SerialName("next_cursor") val nextCursor: String? = null,
)

/** Erro da API no formato RFC 9457 (Problem Details). */
@Serializable
data class ApiProblem(val type: String? = null, val detail: String? = null) {
    /** Código estável, extraído do [type]: `/errors/invalid-credentials` vira `invalid_credentials`. */
    val code: String get() = type?.substringAfterLast('/')?.replace('-', '_') ?: "unknown"
}

// --- corpos de pedido ---

@Serializable
data class LoginRequest(val email: String, val password: String)

@Serializable
data class RegisterRequest(val name: String, val email: String, val password: String)

@Serializable
data class RefreshRequest(@SerialName("refresh_token") val refreshToken: String)

@Serializable
data class EmailRequest(val email: String)

@Serializable
data class ResetPasswordRequest(
    val email: String,
    val code: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class ChangePasswordRequest(
    @SerialName("current_password") val currentPassword: String,
    @SerialName("new_password") val newPassword: String,
)

@Serializable
data class PasswordRequest(val password: String)

@Serializable
data class NoteRequest(val title: String, val body: String)

@Serializable
data class TestNotebookSignInCode(val code: String)
