UPDATE provider_configs
SET config = json_set(config, '$.baseUrl', (SELECT base_url FROM providers WHERE providers.id = provider_configs.provider_id))
WHERE EXISTS (SELECT 1 FROM providers WHERE providers.id = provider_configs.provider_id AND providers.base_url <> '' AND providers.base_url <> coalesce(json_extract(config, '$.baseUrl'), ''));
--> statement-breakpoint
ALTER TABLE `providers` DROP COLUMN `base_url`;
