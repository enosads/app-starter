package com.example.starter.data

import androidx.annotation.StringRes
import com.example.starter.R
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
enum class Role(val wire: String, @StringRes val title: Int, @StringRes val explanation: Int) {
    ADMIN("admin", R.string.administrator, R.string.can_do_everything_including_changing),
    PUBLISH("publish", R.string.publish_notes, R.string.writes_and_deletes_notes),
    TESTS("tests", R.string.test_the_app, R.string.opens_the_test_notebook),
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
    val screenPhrase: UiText?
        get() = if (!errors.isNullOrEmpty() && errors.all { it.message == UNKNOWN_FIELD }) {
            UiText.Resource(R.string.server_outdated)
        } else {
            detail?.let(UiText::Plain)
        }

    /** Código estável, extraído do [type]: `/errors/invalid-credentials` vira `invalid_credentials`. */
    val code: String get() = type?.substringAfterLast('/')?.replace('-', '_') ?: "unknown"
}

// Fora da classe: um `companion` privado esconde o leitor do JSON, e todo erro viraria "sem servidor".
/** O texto do Huma. O `TestUnknownFieldMessage` do backend o prende. */
private const val UNKNOWN_FIELD = "unexpected property"
