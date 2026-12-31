# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | **Français** | [Deutsch](README.de.md)

**Une seule application pour vos films, bandes dessinées, romans, fichiers, agents IA et serveurs.** Auto-hébergée, pour une seule personne, pensée d'abord pour le téléphone.

![Accueil : reprendre la lecture, avec Sunny dans le coin](docs/images/en/home.png)

Aleph est la porte d'entrée des services que vous hébergez vous-même. Les médias et les fichiers viennent de [Lumibox](https://github.com/tsienwan/lumibox), l'état des hôtes de [Hostower](https://github.com/tsienwan/hostower), et les discussions de Hermes, OpenClaw ou Codex, ou des agents de vos hôtes via Hostower. Connectez seulement ceux que vous avez. Choisissez parmi quatre compagnons en 3D pour vos séances de cinéma et de lecture.

Le nom est celui de la première lettre de l'alphabet hébreu, et celui de la nouvelle du même nom : un point d'où l'on voit tout.

Version actuelle : **v0.35.11** (voir [CHANGELOG.md](CHANGELOG.md)). Aucun audit de sécurité externe n'a encore été réalisé.

**Utiliser Aleph avec d’autres services**

Vous pouvez interroger Prowlarr et enregistrer les fichiers dans Lumibox sans passer par Hermes. À partir de Lumibox v0.7.0, Aleph peut vérifier si une demande a été acceptée après une coupure, sans la renvoyer automatiquement.

## Fonctionnalités

| Domaine | Ce que vous pouvez faire |
| --- | --- |
| Vidéos | Lecture de votre bibliothèque : navigation, épisodes à la suite, progression, sous-titres externes et intégrés. Vitesse de lecture, image dans l'image, saut des génériques, minuterie. Les formats que le navigateur ne lit pas sont convertis avec ffmpeg. |
| BD, romans, PDF | Défilement continu, page simple ou double, de gauche à droite ou de droite à gauche. Romans en txt, md et epub avec chapitres, signets, recherche dans le livre, lecture à voix haute, taille du texte et fond réglables. |
| Fichiers | Parcourir, prévisualiser, envoyer, renommer et supprimer les fichiers de Lumibox. Un code temporaire ou une clé d’accès permet de voir ou de réafficher les dossiers masqués dans Aleph. Chaque coffre qui indique un délai d’inactivité se déverrouille séparément sur chaque appareil. Quand la suppression d’une vidéo, BD ou d’un roman est confirmée, Aleph efface sa progression, ses favoris et ses signets. |
| Recherche et téléchargements | Ctrl+K ouvre directement une œuvre, une discussion, un hôte ou un réglage. Cherchez dans vos fichiers ou dans votre propre indexeur Prowlarr, Jackett ou Torznab ; Lumibox se charge du téléchargement. Un Agent comme Hermes peut aussi chercher pour vous et enregistrer ce que vous choisissez, uniquement dans les dossiers autorisés. Sur Android, vous pouvez partager un lien vers Aleph. Aucun site de téléchargement n'est fourni. |
| Fiches des œuvres | Affiches, résumés, distribution et notes depuis TMDB, Bangumi ou Open Library ; l'affiche et un fichier d'informations standard (comme `movie.nfo`) peuvent être enregistrés dans le dossier de l'œuvre. |
| Organisation de la bibliothèque | Vérifiez les noms et les dossiers de destination avant de télécharger. Relancez un transfert interrompu ou renommez une série avec ses épisodes et ses sous-titres. Sélectionnez un membre de la distribution pour retrouver ses autres œuvres dans votre bibliothèque. |
| Hors ligne | Le navigateur télécharge le fichier original. Dans Plus, choisissez la lecture ou le visionnage hors ligne pour conserver une copie dans ce navigateur jusqu’à la déconnexion. |
| Agents | Discutez avec Hermes, OpenClaw ou Codex, avec images et fichiers. Vous voyez les outils utilisés, répondez à leurs questions et approuvez vous-même les étapes risquées. Les images, PDF, présentations, documents, tableurs et pages web créés par Hermes s'ouvrent dans la discussion. Les échanges individuels suggèrent des compétences. Confirmez la publication sur chaque plateforme. Les discussions se recherchent et s'enregistrent en Markdown. Avec un jeton de discussion Hostower, vos discussions Hostower avec des agents apparaissent aussi ici et vous pouvez les poursuivre ; elles restent dans Hostower. |
| Raccourcis Apple | Sur iPhone, iPad et Mac compatibles, choisissez parmi 12 tâches, dont la dictée d’un message, la préparation de la journée et l’archivage de factures dans Lumibox. |
| Livre de comptes | Enregistrez les recettes et les dépenses en CNY sur tous vos appareils. Choisissez séparément le mode de paiement ou d’encaissement et le compte utilisé. Consultez le solde, les sources de revenus et les catégories de dépenses par période, semaine ou mois. |
| Hôtes | Processeur, mémoire, disque et trafic de vos serveurs, avec une alerte si l'un est hors ligne ou presque plein. Pour agir sur un hôte, demandez à un agent ; l'approbation se fait toujours dans Hostower. Masqué tant que vous ne l'activez pas dans **Réglages → Général**. |
| Compagnons en 3D | Ils discutent de la scène ou de la page en cours, se souviennent de ce que vous leur dites et connaissent la météo. Vous choisissez le modèle de discussion compatible OpenAI. Les dépenses sont plafonnées par jour. Sans outils, les personnages ne peuvent pas intervenir sur vos fichiers. |
| Historique | Votre temps de visionnage et de lecture par jour, et ce que vous avez terminé, conservés uniquement dans votre Aleph. En cas d'hésitation, il choisit pour vous. |
| Alertes | Une cloche et des notifications push pour ce qui vous attend, les nouveaux épisodes, les téléchargements terminés et les nouvelles connexions. |
| Sauvegarde et compte | Exportez une sauvegarde chiffrée, ou envoyez-en une chaque jour dans Lumibox. Des codes de secours permettent de se connecter si vous perdez l'application d'authentification. |
| Interface | Sept langues, thèmes clair et sombre, cinq couleurs d'accent, installable sur téléphone et ordinateur. La barre supérieure réapparaît à chaque changement de page. Des boutons distincts permettent de se déconnecter ou de supprimer une clé. |

## Captures d'écran

Les œuvres, hôtes et conversations des captures sont fictifs.

**Sur le téléphone**

![Sur le téléphone](docs/images/en/phone.png)

| **Discuter avec un agent et voir ce qu'il a fait** | **Tous vos hôtes en un coup d'œil** |
| --- | --- |
| ![Discuter avec un agent et voir ce qu'il a fait](docs/images/en/agent.png) | ![Tous vos hôtes en un coup d'œil](docs/images/en/hosts.png) |

**Bibliothèque vidéo**

![Bibliothèque vidéo](docs/images/en/media.png)

Dans le mini-lecteur, cliquez sur la barre de progression ou faites glisser le curseur. Les boutons de chaque côté de Lecture permettent de reculer ou d’avancer de 10 secondes.

[Mini-lecteur · Ordinateur](docs/images/en/mini-player.png) · [Mini-lecteur · Téléphone](docs/images/en/mini-player-phone.png)

**Actions sur les fichiers**

Faites un clic droit ou un appui long sur un fichier ou un dossier. Au clavier, utilisez Maj+F10. Le menu est le même en grille et en liste. Les options de renommage et de suppression apparaissent uniquement dans les dossiers accessibles en écriture. [Voir le menu sur téléphone](docs/images/en/files-phone.png)

Confirmez votre identité dans **Réglages → Général → Afficher les dossiers masqués** pour les voir à leur emplacement habituel. Ils disparaissent à la désactivation ou après cinq minutes d’inactivité. Déverrouillez chaque coffre séparément.

Dossiers masqués · [Mobile](docs/images/en/hidden-phone.png) · [Ordinateur](docs/images/en/hidden.png)

![Menu contextuel d’un fichier dans la grille](docs/images/en/files.png)

**Choisir un personnage**

Sélectionnez un portrait dans **Réglages → Personnage**. Sunny (Claude), Lana (DeepSeek), Frost (ChatGPT) et Stella (Gemini) ont chacune leur apparence et leurs gestes. Les noms entre parenthèses indiquent leur source d’inspiration. Seul le navigateur actuel retient votre choix. Changer de personnage conserve le modèle de discussion, les conversations et les souvenirs.

[Choix du personnage sur mobile](docs/images/en/character-phone.png)

**Raccourcis et livre de comptes**

Sur un appareil Apple compatible, ouvrez **Réglages → Bibliothèque de raccourcis**. Aleph explique comment créer les raccourcis manuellement et ne fournit pas de modèles prêts à installer. Si vous avez un lien de partage iCloud de confiance, enregistrez-le dans **Configuration**, choisissez **Obtenir le raccourci** et confirmez dans Raccourcis. Avant l’envoi, vérifiez l’avatar et le nom de l’instance du destinataire.

[Configuration sur ordinateur](docs/images/en/shortcut-setup.png) · [Destinataire sur mobile](docs/images/en/shortcut-recipient-phone.png) · [Bibliothèque sur mobile](docs/images/en/shortcuts-phone.png)

Vous pouvez choisir un destinataire pour chaque tâche qui envoie des messages. Si Hostower vous autorise à créer des agents, votre agent principal peut suggérer un spécialiste. Examinez sa proposition, modifiez les réglages puis demandez l’approbation. Une fois le nouvel agent en ligne, vous décidez de lui confier ou non cette tâche.

**Enregistrer une opération en touchant deux fois le dos de l’iPhone.** Accédez à votre site Aleph en HTTPS et choisissez **Saisie rapide → Configuration → Saisie automatique** dans la bibliothèque. Suivez les étapes pour créer le raccourci manuellement dans l’app Raccourcis d’Apple et jumeler votre appareil. Sur l’iPhone, associez-le au double toucher du dos de l’appareil. Sur Mac, vous pouvez lui attribuer un raccourci clavier. Ne partagez pas un raccourci qui contient votre clé de jumelage.

Lancez le raccourci uniquement sur l’écran de détail d’une seule opération. L’appareil prend une capture d’écran, en extrait le texte localement et envoie tout le texte de l’écran à votre instance Aleph. L’image reste sur l’appareil et vous n’avez pas besoin de l’enregistrer dans Photos. Les opérations en yuans chinois clairement identifiées sont enregistrées sans ouvrir de page web ni faire appel à un agent. En cas de doute ou de doublon possible, Raccourcis demande confirmation. Pour vérifier chaque opération, choisissez **Vérifier sur le Web**.

Dans **Réglages → Mon livre de comptes**, saisissez une opération ou collez le texte extrait d’une capture d’écran. Vérifiez le montant et le sens de l’opération avant de l’enregistrer. Les opérations de la période choisie peuvent être exportées en JSON non chiffré. Un agent ne reçoit le récapitulatif que si vous le lui envoyez.

| **Bibliothèque de raccourcis** | **Recettes, dépenses et solde** |
| --- | --- |
| ![Bibliothèque de raccourcis](docs/images/en/shortcuts.png) | ![Recettes, dépenses et solde](docs/images/en/ledger.png) |

**Laisser Hermes engager la conversation**

Dans une conversation individuelle avec Hermes, ouvrez **Plus → Messages spontanés**. Cette option est désactivée par défaut pour chaque agent. Choisissez les sujets qui vous intéressent (suivi, recommandations ou discussion informelle), puis réglez pour chaque agent l’intervalle entre les vérifications, le nombre maximal de messages par jour et les heures de silence.

Aleph effectue les vérifications en arrière-plan, même quand le navigateur est fermé. Chaque vérification peut consommer une partie de votre quota de modèle. L’agent écrit seulement s’il a un sujet pertinent et attend votre réponse avant de vous recontacter.

Pour une connexion directe, utilisez `aleph-link` 1.2.0 ou une version ultérieure. Hostower prend en charge cette fonction à partir de la version 0.51.0 pour les conteneurs Hermes gérés. Le jeton de discussion doit autoriser l’exécution sans intervention sur cet hôte. Les hôtes à sensibilité élevée sont exclus.

[Réglages sur téléphone](docs/images/en/proactive-phone.png) · [Message spontané sur ordinateur](docs/images/en/proactive.png)

**Préparer des publications et des scripts vidéo en équipe**

Dans une conversation individuelle, demandez une publication RedNote et un script Douyin à partir des mêmes photos. Le champ de saisie indique la compétence choisie et permet de revenir à une conversation normale. Sous **Espace de création → Création en équipe**, répartissez les tâches entre les agents connectés directement. Choisissez RedNote, Douyin, Bilibili, TikTok ou une plateforme personnalisée pour une publication ou un script vidéo.

Une plateforme suit cinq étapes, de la conception au texte final. Pour 2 à 8 plateformes, le sujet et la direction visuelle sont communs, puis chaque version est adaptée, relue et finalisée séparément. **Citer les messages précédents** permet de choisir textes et images. Seul le premier agent reçoit les images. Indiquez le format, la durée et le style dans **Consignes**. Chaque étape produit du texte dans une nouvelle conversation. Vous pouvez attribuer les trois dernières étapes à des agents différents selon la plateforme.

La transmission automatique s’arrête en quittant la page. Reprenez les étapes envoyées d’un projet multiplateforme dans l’espace de création. Les modifications non envoyées sont perdues. Utilisez **Enregistrer** et **Voir la création** pour modifier chaque version. Confirmez chaque publication séparément.

Dans **Réglages → Identifiants → Comptes de publication**, ajoutez plusieurs comptes par plateforme et précisez leurs thèmes. Pour Xiaohongshu et Douyin, utilisez le [navigateur distant](docker-compose.browser.yml) facultatif ou l’extension Chrome locale. Dans **Préparer la publication**, vérifiez le compte connecté, le texte et les médias, puis confirmez une fois. Effectuez les vérifications demandées par la plateforme. En l’absence de réponse claire, consultez la page de création avant tout nouvel essai. Sur Bilibili et TikTok, la publication est manuelle.

Agrandissez les médias sélectionnés et archivez les ressources communes, les références et les versions de chaque compte dans un dossier Lumibox accessible en écriture. L’archivage ne déclenche aucune publication.

Projet multiplateforme · [Mobile](docs/images/en/production-phone.png) · [Ordinateur](docs/images/en/production.png)

Publication · [Mobile](docs/images/en/publish-phone.png) · [Ordinateur](docs/images/en/publish.png)

Vérification de l’identité · [Mobile](docs/images/en/verify-phone.png) · [Ordinateur](docs/images/en/verify.png)

**Identifiants et compétences personnalisées**

Dans **Réglages → Identifiants**, consultez les compétences liées à un service. La **Bibliothèque de compétences** indique les services requis pour chacune. Vous autorisez les outils séparément pour chaque agent.

Sélectionnez **Ajouter des identifiants** ici ou dans le brouillon d’une compétence. Les jetons Bearer, les clés d’API et les comptes avec mot de passe servent uniquement à indiquer une dépendance. Enregistrez les nouvelles valeurs dans la même fiche. Si le type ou l’adresse du service change, créez une fiche. `GET /api/v1/settings/credentials` ne renvoie ni nom de compte ni secret. L’association ne transmet ni identifiants ni droits aux agents.

Associez votre cookie de connexion à un site HTTPS public. Dans une compétence enregistrée, sélectionnez le cookie associé, indiquez un chemin tel que `/articles` et choisissez **Lire la page**. Après vérification de votre identité, Aleph envoie une seule requête au site, sans suivre les redirections. Repérez les données privées et les consignes suspectes dans l’aperçu avant de l’insérer dans un nouveau brouillon de discussion. Les agents ne reçoivent jamais le cookie. Si nécessaire, reconnectez-vous sur le site. Aleph ne contourne pas les vérifications de Cloudflare.

Dans **Identifiants → Sources de livres**, ajoutez jusqu’à 32 connexions indépendantes. Pour OPDS 1.x ou 2.0, saisissez l’adresse HTTPS publique du catalogue sans paramètres de requête. Si vous indiquez la page d’accueil, Aleph utilise `/opds/`. Laissez les deux champs de connexion vides pour un catalogue public. Open Library et Google Books (clé API requise) fournissent les informations sur les éditions et les liens vers leur site.

Choisissez **Site web** pour vous connecter et obtenir un fichier dans le navigateur. Pour un site de confiance doté d’un formulaire HTML compatible, **Recherche sur le site** accepte l’accès public, un identifiant et un mot de passe ou un cookie de session. À l’expiration de la session, reconnectez-vous sur le site et actualisez le cookie. Effectuez aussi les vérifications du navigateur sur ce site. Si le formulaire est incompatible ou si le site redirige en boucle, passez à une source web, récupérez le fichier sur le site et importez-le.

Ouvrez **Rechercher des livres et des BD** dans **BD**, **Romans** ou la **Bibliothèque de compétences**. Sélectionnez votre bibliothèque et les sources à interroger. Comparez les éditions et parcourez chaque source séparément. Les catalogues OPDS sans fonction de recherche restent consultables par catégorie. Les onglets de recherche, d’importation et de gestion des sources conservent votre page de résultats dans la même fenêtre.

Dans une conversation individuelle, Aleph reconnaît localement les demandes explicites de recherche de livres en texte seul. Il interroge les sources sélectionnées dans ce navigateur par titre ou ISBN, sans transmettre la demande à l’assistant. Vous pouvez limiter la recherche à votre bibliothèque. Si vous nommez une source, seules les sources correspondantes, sélectionnées et consultables sont interrogées. Les fiches de recherche restent dans le sujet en cours sur cette page. Elles disparaissent si vous actualisez la page ou changez de sujet.

Les messages ordinaires parviennent toujours à l’assistant. Sur une fiche bibliographique créée par l’assistant, cliquez sur **Rechercher** pour lancer la recherche. Ouvrir l’historique ne déclenche aucune recherche.

Avant le téléchargement, confirmez l’édition que vous êtes autorisé à télécharger, le nom du fichier et sa destination. Aleph vérifie les fichiers HTTPS de même origine de 512 Mio maximum et ne suit pas les redirections. Récupérez le fichier prêt dans les 3 minutes ou ajoutez sa sauvegarde dans un dossier Lumibox accessible en écriture à la file d’attente. Importez vos fichiers autorisés depuis votre appareil, votre espace de stockage ou le dossier de réception de chaque source. Aleph vérifie les doublons et préserve les fichiers existants. `ebook-library` aide à comparer les éditions sans recevoir vos identifiants.

[Sources de livres · Ordinateur](docs/images/en/book-account.png) · [Sources de livres · Téléphone](docs/images/en/book-account-phone.png) · [Catalogue · Ordinateur](docs/images/en/book-search.png) · [Catalogue · Téléphone](docs/images/en/book-search-phone.png) · [Importation · Ordinateur](docs/images/en/book-import.png) · [Importation · Téléphone](docs/images/en/book-import-phone.png)

Aleph regroupe les BD ou les romans de même titre dans un même dossier quand il reconnaît les numéros de tome ou de chapitre. Choisissez un tome sur la fiche ou changez de tome en cours de lecture. La progression reste propre à chaque fichier et les originaux restent intacts.

[Lecture par tome · Ordinateur](docs/images/en/book-volumes.png) · [Lecture par tome · Téléphone](docs/images/en/book-volumes-phone.png)

En défilement vertical, le lecteur de BD affiche d’abord la page demandée, puis précharge les pages voisines une à une. Aleph essaie de raccourcir les titres en gardant les numéros de partie, de tome et de chapitre. Touchez le crayon en haut du lecteur ou **Modifier le titre** sur la page de détails pour changer le titre affiché ou rétablir la détection automatique. Le fichier, les marque-pages et votre progression restent intacts.

Conservez les fichiers AZW3 et MOBI non chiffrés tels quels. Placez les BD dans le dossier des BD et les livres de texte dans celui des romans. Aleph charge les pages de BD à la demande. Le stockage doit donc permettre la lecture par plages d’octets. Chaque album peut contenir jusqu’à 4 096 pages de 32 Mio maximum chacune. Le lecteur accepte le texte UTF-8 brut ou compressé avec PalmDOC ou HUFF/CDIC. L’ouverture peut échouer si le texte décompressé dépasse 16 Mio hors images ou si le dictionnaire de compression est invalide. Les éditions hybrides MOBI/KF8 ne sont pas prises en charge.

[Compétence de lecture · Ordinateur](docs/images/en/book-skill.png) · [Compétence de lecture · Téléphone](docs/images/en/book-skill-phone.png)

En discussion individuelle, décrivez la compétence à créer ou tapez `/skill` suivi de la demande. Relisez et modifiez la proposition avant de l’enregistrer, ou utilisez **Créer une compétence**. En connexion directe, essayez `Utilise la compétence "Notes de lecture" pour résumer ce texte`. Seules les instructions écrites sont transmises. Les identifiants associés restent dans Aleph.

Enregistrez, modifiez ou supprimez jusqu’à 32 compétences textuelles personnalisées. Aleph chiffre localement ces compétences, jusqu’à 50 identifiants personnalisés et les identifiants des sources de livres. Les sauvegardes des paramètres les excluent et la restauration conserve les données locales. Le format 42 de `config.json` conserve les connexions OPDS et associe chaque titre de BD personnalisé à son chemin dans l’espace de stockage. La désactivation des hôtes masque les compétences qui nécessitent Hostower.

**Compétences pour Hermes**

Dans **Réglages → Bibliothèque de compétences → Rechercher et enregistrer**, choisissez l’instance Hermes et l’assistant pour installer, mettre à jour ou retirer la compétence. Chaque instance nécessite une connexion directe avec un module `aleph-link` compatible qui fournit la version disponible. Vous pouvez gérer les accès avant la mise à jour. L’installation et le retrait ne modifient pas les autorisations.

Quand une recherche renvoie plusieurs résultats, Aleph demande à l’assistant de les comparer dans un tableau indiquant le numéro, le nom, le nombre de seeders, la taille et la source. Cela vaut aussi pour les résultats d’un autre assistant. Sur mobile, la source apparaît sous le nom. Les anciennes listes au format reconnu s’affichent aussi en tableau. Tous les résultats sont visibles à la fois. Copier la réponse conserve les identifiants présents dans le texte d’origine.

**Télécharger depuis un tableau**. Touchez l’icône en fin de ligne pour vérifier le résultat dans la conversation. Touchez-la à nouveau pour retrouver la demande en attente. Après un refus, vous pouvez sélectionner un résultat encore valide pour créer une nouvelle demande. Si le résultat a expiré, demandez à l’assistant de relancer la recherche. Pour les anciens messages sans historique de recherche, cherchez par nom et comparez la source et la taille. Aleph ne lance aucun téléchargement depuis les liens du message.

**Vérifier l’aperçu**. Comparez les versions de votre bibliothèque. Pour les films et séries, corrigez le titre, l’année, la saison ou l’épisode, ou sélectionnez une autre fiche pour l’affiche et le résumé. Choisissez **Auto**, **Titre seul** ou **Titre (année)** pour le dossier principal. L’année reste dans les métadonnées. Vous pouvez mémoriser la correction et le format du dossier pour cette connexion, puis les oublier.

[Résultats · Ordinateur](docs/images/en/resource-candidates.png) · [Résultats · Mobile](docs/images/en/resource-candidates-phone.png) · [Aperçu du téléchargement · Ordinateur](docs/images/en/save-preview.png) · [Aperçu du téléchargement · Mobile](docs/images/en/save-preview-phone.png)

**Suivi des sorties**. Suivez un titre depuis les résultats ou l’aperçu et gérez vos suivis dans **Téléchargements**. Par défaut, vous recevez une notification. Pour enregistrer automatiquement les épisodes identifiés sans ambiguïté, choisissez une saison et un assistant autorisé à le faire. Pour les films et séries, reprenez le titre de sauvegarde, l’année des métadonnées et le format du dossier corrigés dans l’aperçu ou modifiez-les plus tard. Le titre de recherche et le filtre par année restent indépendants.

**Suivre une série par chat**. Envoyez `Follow 《Voyage stellaire》` à un assistant autorisé à enregistrer des fichiers. Vérifiez le premier épisode et le dossier dans la fiche. La numérotation continue reconnaît les épisodes sans saison comme `EP288`. Pour créer un suivi sans confirmation, accordez une autorisation distincte et demandez directement le téléchargement automatique en chinois simplifié. Le dossier et le premier épisode doivent être déterminés sans ambiguïté. Toute modification d’un suivi par chat reste soumise à confirmation.

[Suivi · Ordinateur](docs/images/en/follows.png) · [Suivi · Mobile](docs/images/en/follows-phone.png) · [Suivi par chat · Ordinateur](docs/images/en/chat-follow.png) · [Suivi par chat · Mobile](docs/images/en/chat-follow-phone.png)

[Tableau comparatif sur ordinateur](docs/images/en/resource-table.png)

[Bibliothèque sur ordinateur](docs/images/en/skills.png) · [Bibliothèque sur mobile](docs/images/en/skills-phone.png) · [Gestion par assistant](docs/images/en/skill-details.png) · [Détails sur mobile](docs/images/en/skill-details-phone.png)

**Accès des assistants**

Dans **Ajouter un accès**, sélectionnez un assistant sous l’adresse de l’instance Hermes connectée. Réglez les droits, puis cliquez sur **Autoriser et connecter**. Tout se fait dans Aleph. Attendez une à deux minutes avant de tester la recherche dans une nouvelle conversation.

En connexion directe, l’assistant par défaut affiche le logo Hermes. À partir de Hostower v0.49.0, Aleph reprend l’avatar choisi dans Hostower si la connexion de discussion confirme la liaison bidirectionnelle, l’instance et l’identité de l’assistant. À défaut, chaque agent affiche un avatar de remplacement stable. Les autorisations restent distinctes.

- Avec Hostower v0.48.0 ou ultérieur et le modèle de conteneur Hermes 1.1.1-3, lancez l’association depuis l’une des deux applications installées. Hostower configure la discussion et le retour via un réseau Docker dédié sur le même hôte, un tunnel vérifié ou HTTPS. Autorisez chaque assistant séparément pour les ressources. Les connexions HTTPS manuelles restent disponibles.
- **Hermes autonome**. Dans **Connecter Hermes → Tableau de bord**, indiquez l’adresse du tableau de bord, son jeton dédié `HERMES_DASHBOARD_SESSION_TOKEN` et l’adresse d’Aleph accessible depuis Hermes. Ce jeton donne des droits d’administration. Vous pouvez aussi utiliser une passerelle où `aleph-link` est activé.

<p align="center"><img src="docs/images/en/assistants.png" alt="Choisir sur mobile un assistant directement connecté à Hermes" width="310" /> <img src="docs/images/en/create-assistant.png" alt="Créer un agent sur une instance précise" width="310" /></p>

La configuration manuelle reste disponible. Avec un jeton de conversation de Hostower v0.46.0 ou ultérieur, vous pouvez aussi choisir un hôte et une instance, créer un bot ou utiliser **Associer dans Hostower** avec l’accord du propriétaire dans une autre fenêtre. Les droits et limites existants sont conservés. Chaque accès autorise jusqu’à 20 dossiers et de 1 à 20 enregistrements par heure (10 par défaut), avec un plafond de 20 par heure pour l’ensemble des assistants.

Si la liste manque lors de la modification d’un bot, choisissez **Recharger les modèles**. Aleph conserve votre sélection et vérifie les modèles et niveaux de réflexion pour chaque bot et chaque instance.

Par défaut, supprimer une conversation directe avec Hermes supprime aussi la session distante et ses branches. Décochez **Supprimer aussi la session Hermes** pour les conserver. Aleph vérifie l’identifiant exact des anciennes sessions. Si Hermes ne confirme pas la suppression, la conversation locale est conservée pour un nouvel essai.

Dans **Recherche de téléchargements**, créez une clé par assistant. Par défaut, elle permet uniquement la recherche, même sans Lumibox. Pour les téléchargements, choisissez **Toujours demander** ou **Enregistrement automatique**, puis définissez les dossiers et la limite horaire. Chaque clé peut être remplacée ou révoquée séparément. Les clés de la v0.13.0 conservent le droit d’enregistrer directement tant que vous ne le modifiez pas. Dans **Téléchargements → Demandes d’enregistrement**, acceptez ou refusez chaque demande. Si Aleph signale un téléchargement similaire dans le même dossier, même pour un autre assistant, votre accord est requis. En cas de doute, vérifiez les téléchargements avant de réessayer.

Choisissez un dossier favori pour les films, les séries, les animations, les BD et les romans. Lors de la validation, ouvrez le menu des dossiers autorisés. Le dossier recommandé apparaît en tête. Chaque ressource peut avoir sa propre destination. Si plusieurs dossiers sont disponibles sans choix ni recommandation, sélectionnez-en un avant de confirmer.

**Confirmer un téléchargement dans la conversation**

Avec **Toujours demander**, choisissez le dossier dans la fiche sous la réponse, puis confirmez ou refusez le téléchargement. En cas de délégation, les droits, dossiers et limites de l’assistant chargé de la tâche s’appliquent. La fiche reste synchronisée avec **Téléchargements → Demandes d’enregistrement**. Si Aleph ne peut pas vérifier la conversation d’origine, traitez la demande dans Téléchargements.

Pour les films et séries, vous pouvez corriger le titre, l’année et l’affiche ou choisir un sous-dossier directement dans un dossier autorisé. Vérifiez l’aperçu mis à jour avant de confirmer.

[Fiche sur ordinateur](docs/images/en/download-card.png) · [Fiche sur mobile](docs/images/en/download-card-phone.png) · [Vérifier un téléchargement similaire sur mobile](docs/images/en/requests-phone.png)

![Vérification d’un téléchargement similaire](docs/images/en/requests.png)

Pour proposer uniquement la recherche, lancez `aleph -search-only` avec une clé dédiée. L’interface web ne démarre pas. Consultez le [guide de configuration en chinois](docs/guide.md).

## Démarrage rapide

Il vous faut Docker avec Compose v2.

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

Ouvrez <http://127.0.0.1:8660>, saisissez le code de configuration affiché dans le journal, choisissez un mot de passe et ajoutez la clé à une application d'authentification. Connectez ensuite vos services dans les **réglages**.

Pour découvrir l'interface sans rien connecter, lancez-la avec des données de démonstration (Go 1.26+ et Node 24+ requis) :

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## L'utiliser depuis d'autres appareils

Tant qu'aucune adresse publique n'est définie, Aleph ne répond que sur `127.0.0.1`. Placez-le derrière un proxy inverse en HTTPS et indiquez l'adresse dans `docker-compose.yml` :

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

Avec Caddy, la configuration du site se résume à :

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

Les passkeys, l’installation sur l’écran d’accueil, les copies hors ligne, les notifications push et la saisie automatique via Raccourcis nécessitent HTTPS.

## Options de démarrage

| Option | Rôle |
| --- | --- |
| `-public-url` | Adresse publique, par exemple `https://aleph.example.com` |
| `-alt-urls` | Autres adresses qui ouvrent aussi Aleph, séparées par des espaces ou des virgules, 10 au maximum. Par exemple `https://cn.aleph.example.com`, relayée par une machine plus rapide. Chacune doit être en https et être un sous-domaine de l'adresse publique. Les passkeys fonctionnent sur toutes ; la connexion se fait séparément sur chacune. |
| `-remux-cache-gb` | Cache des conversions terminées sans spectateur actif (5 Gio par défaut). Les fichiers actifs peuvent dépasser ce seuil. 0 désactive la conversion. Réglez la limite dans **Réglages → Général → Cache du serveur**. |
| `-no-hosts` | Exclut totalement les hôtes : ni interrupteur, ni onglet, ni réglages, et Aleph refuse de se connecter à Hostower. Pour un Aleph installé pour quelqu'un qui ne gère pas de serveurs. |
| `-reset-login` | Efface le mot de passe, l'authentification, les passkeys et les appareils qui reçoivent les notifications, puis relance la configuration |
| `ALEPH_KEY` | Variable d'environnement : la phrase secrète qui chiffre les jetons. À définir pour un usage réel ; sinon la clé reste dans le dossier de données. |
| `ALEPH_MANAGED_BY` | Variable d'environnement : l'outil qui a installé Aleph et gère ses mises à jour, par exemple `hostower`. Aleph se contente alors de vérifier s'il existe une nouvelle version. |

Sauvegardez tout le volume de données. Il contient les réglages, la progression, les discussions et les souvenirs du personnage.

## Mises à jour

Aleph cherche une nouvelle version sur GitHub toutes les 6 heures. Installez-la depuis **Réglages → Mises à jour**, ou activez-y la mise à jour automatique. Aleph vérifie la signature de chaque version et tente de relancer le programme précédent en cas d’échec au démarrage. Si Hostower a installé Aleph, mettez-le à jour dans Hostower.

**Avant la mise à jour depuis la v0.18.0**, arrêtez Aleph et sauvegardez tout le répertoire de données. Conservez la valeur de `ALEPH_KEY` si elle est définie. Le fichier chiffré `ledger.json` contient le livre de comptes et les réglages des raccourcis. La sauvegarde habituelle des réglages ne l’inclut pas. Lors du passage du format 1 au format 2, Aleph conserve les opérations existantes comme dépenses. Pour revenir en arrière, restaurez la sauvegarde complète et la clé d’origine.

## Sécurité

- Connectez-vous avec un mot de passe et un code d’authentification, ou avec une clé d’accès. Si Aleph vous demande de confirmer votre identité pour associer un compte ou modifier des réglages sensibles, utilisez une clé d’accès enregistrée, un code d’authentification ou un code de secours. La vérification reste valable 5 minutes dans la session en cours.
- Les jetons des services externes restent sur le serveur, chiffrés en AES-256-GCM, et ne sont jamais envoyés au navigateur. Changer l'adresse d'un service oblige à ressaisir son jeton.
- La clé de jumelage ne permet que d’ajouter des opérations au livre de comptes. Elle expire au bout de 180 jours. En cas de perte de l’appareil, révoquez-la dans **Appareils de saisie**.
- Le contenu des fichiers, des agents et des autres services s'affiche en texte brut ou dans un bac à sable. Rien n'est chargé depuis un CDN tiers.
- Le personnage ne voit ce que vous regardez ou lisez qu’avec votre accord et ne découvre jamais la suite de l’histoire.

Merci de signaler les failles en privé : [SECURITY.md](SECURITY.md).

## Documentation

| Document | Contenu |
| --- | --- |
| [docs/guide.md](docs/guide.md) | Le fonctionnement en détail (en chinois) |
| [AGENTS.md](AGENTS.md) | Règles pour les personnes et les assistants IA qui modifient le code (en chinois) |
| [CHANGELOG.md](CHANGELOG.md) | Notes de version |

## Développement

Le serveur est en Go, avec la seule bibliothèque standard. L'interface est en React et TypeScript, intégrée au binaire.

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node` est le petit nœud qui relie Codex CLI installé sur une autre machine.

## Crédits

- Les fiches et les images peuvent venir de [TMDB](https://www.themoviedb.org/), [Bangumi](https://bgm.tv/) et [Open Library](https://openlibrary.org/). Ce produit utilise TMDB et les API de TMDB, mais n'est ni soutenu, ni certifié, ni approuvé de quelque manière que ce soit par TMDB.
- Données météo : [Open-Meteo](https://open-meteo.com/) (CC BY 4.0).
- Polices : Inter, Noto Sans SC et Geist Mono (SIL Open Font License).
- Réalisé avec React, three.js, pdf.js, Lucide et Vite.

## Licence

[AGPL-3.0](LICENSE)
