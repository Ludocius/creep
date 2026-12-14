package com.example.preview

import java.net.URI
import org.springframework.http.HttpMethod
import org.springframework.http.ResponseEntity
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestHeader
import org.springframework.web.bind.annotation.RestController
import org.springframework.web.client.RestTemplate

data class PreviewRequest(val url: String)

val ALLOWED_HOSTS = setOf("cdn.example.com", "images.example.com")

@RestController
class PreviewController(
    private val restTemplate: RestTemplate,
    private val audit: AuditLog,
) {
    @PostMapping("/preview")
    fun preview(
        @RequestBody request: PreviewRequest,
        @RequestHeader("X-Tenant") tenant: String,
    ): ResponseEntity<String> {
        audit.record(tenant, "preview")
        val target = URI.create(request.url.trim())
        if (target.scheme != "https" || target.host !in ALLOWED_HOSTS) {
            return ResponseEntity.badRequest().build()
        }
        val response = restTemplate.exchange(
            target,
            HttpMethod.GET,
            null,
            String::class.java,
        )
        return ResponseEntity.ok(response.body)
    }
}
