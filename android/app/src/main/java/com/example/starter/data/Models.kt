package com.example.starter.data

import java.time.OffsetDateTime
import kotlinx.serialization.KSerializer
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder

// Os modelos da API saem do contrato do backend, em `GeneratedModels.kt` (ADR 09). Aqui mora o
// que o app acrescenta a eles.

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

/** `roles` é texto cru: permissão nova no servidor não pode derrubar a leitura da conta num app antigo. */
fun User.can(role: Role): Boolean = role.wire in roles || Role.ADMIN.wire in roles

/** Erro da API no formato RFC 9457 (Problem Details). */
@Serializable
data class ApiProblem(
    val type: String? = null,
    val detail: String? = null,
    val errors: List<FieldError>? = null,
) {
    @Serializable
    data class FieldError(val message: String? = null)

    /**
     * A frase para a tela. Quando **tudo** o que o servidor recusou é campo que ele não conhece,
     * o dado está certo e quem está atrasado é ele: "dados inválidos" mandaria a pessoa procurar
     * um erro que não cometeu.
     */
    val screenPhrase: String?
        get() = if (!errors.isNullOrEmpty() && errors.all { it.message == UNKNOWN_FIELD }) OUTDATED_SERVER else detail

    /** Código estável, extraído do [type]: `/errors/invalid-credentials` vira `invalid_credentials`. */
    val code: String get() = type?.substringAfterLast('/')?.replace('-', '_') ?: "unknown"
}

// Fora da classe: um `companion` privado esconde o leitor do JSON no aparelho.
/** O texto do Huma. O `TestUnknownFieldMessage` do backend o prende. */
private const val UNKNOWN_FIELD = "unexpected property"
private const val OUTDATED_SERVER = "The server does not know part of this screen yet. Try again later."
