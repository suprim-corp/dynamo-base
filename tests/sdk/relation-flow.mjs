import assert from "node:assert/strict"
import { client, isClientError, step } from "./harness.mjs"

export async function runRelationFlow(adminPb, baseUrl) {
  let orgs
  let tags
  let authors
  let books
  let comments
  let commentsService
  let acme
  let goTag
  let rustTag
  let sqlTag
  let ada
  let secretAuthor
  let secretBook
  let firstBook

  await step("relation collections validate targets and expose metadata", async () => {
    orgs = await adminPb.collections.create({
      name: "sdk_rel_orgs",
      type: "base",
      fields: [{ name: "name", type: "text", required: true }],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    tags = await adminPb.collections.create({
      name: "sdk_rel_tags",
      type: "base",
      fields: [{ name: "name", type: "text", required: true }],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    authors = await adminPb.collections.create({
      name: "sdk_rel_authors",
      type: "base",
      fields: [
        { name: "name", type: "text", required: true },
        { name: "public", type: "bool" },
        { name: "secret", type: "text", hidden: true },
        { name: "org", type: "relation", collectionId: orgs.id, maxSelect: 1 },
      ],
      listRule: "",
      viewRule: "public = true",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    books = await adminPb.collections.create({
      name: "sdk_rel_books",
      type: "base",
      fields: [
        { name: "title", type: "text", required: true },
        { name: "author", type: "relation", collectionId: authors.id, maxSelect: 1, cascadeDelete: true, indexed: true },
        { name: "tags", type: "relation", collectionId: tags.id, maxSelect: 2, indexed: true },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    const authorField = books.fields.find((f) => f.name === "author")
    assert.equal(authorField.type, "relation")
    assert.equal(authorField.collectionId, authors.id)
    assert.equal(authorField.maxSelect, 1)
    assert.equal(authorField.cascadeDelete, true)
    assert.equal(authorField.indexed, true)
    assert.equal(books.fields.find((f) => f.name === "tags").indexed, true)
    comments = await adminPb.collections.create({
      name: "sdk_rel_comments",
      type: "base",
      fields: [
        { name: "body", type: "text", required: true },
        { name: "book", type: "relation", collectionId: books.id, maxSelect: 1, indexed: true },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
  })

  const orgsService = adminPb.collection("sdk_rel_orgs")
  const tagsService = adminPb.collection("sdk_rel_tags")
  const authorsService = adminPb.collection("sdk_rel_authors")
  const booksService = adminPb.collection("sdk_rel_books")
  commentsService = adminPb.collection("sdk_rel_comments")

  await step("creating relation records validates referenced ids", async () => {
    acme = await orgsService.create({ name: "Acme" })
    goTag = await tagsService.create({ name: "go" })
    rustTag = await tagsService.create({ name: "rust" })
    sqlTag = await tagsService.create({ name: "sql" })
    ada = await authorsService.create({ name: "Ada", public: true, org: acme.id, secret: "ada-secret" })
    secretAuthor = await authorsService.create({
      name: "Secret",
      public: false,
      org: acme.id,
      secret: "secret-value",
    })
    const book = await booksService.create({
      title: "Book One",
      author: ada.id,
      tags: [goTag.id, rustTag.id],
    })
    secretBook = await booksService.create({ title: "Book Secret", author: secretAuthor.id })
    firstBook = book
    await commentsService.create({ body: "First comment", book: book.id })
    assert.equal(book.author, ada.id)
    assert.deepEqual(book.tags, [goTag.id, rustTag.id])
    assert.equal(secretBook.author, secretAuthor.id)

    await assert.rejects(
      booksService.create({ title: "Broken", author: "missing00000001" }),
      isClientError(400, (err) => {
        assert.equal(err.response.data.author.message, "Relation record was not found.")
      }),
    )
    await assert.rejects(
      booksService.create({
        title: "Too many tags",
        author: ada.id,
        tags: [goTag.id, rustTag.id, sqlTag.id],
      }),
      isClientError(400, (err) => {
        assert.ok(err.response.data.tags)
      }),
    )
  })

  await step("records.getOne and getList expand nested relations", async () => {
    const book = await booksService.getOne(secretBook.id, { expand: "author,author.org" })
    assert.equal(book.expand.author.name, "Secret")
    assert.equal(book.expand.author.expand.org.name, "Acme")

    const one = await booksService.getFirstListItem('title = "Book One"')
    const expanded = await booksService.getOne(one.id, { expand: "author,author.org,tags" })
    assert.equal(expanded.author, ada.id)
    assert.equal(expanded.expand.author.name, "Ada")
    assert.equal(expanded.expand.author.expand.org.name, "Acme")
    assert.deepEqual(
      expanded.expand.tags.map((t) => t.name),
      ["go", "rust"],
    )

    const list = await booksService.getList(1, 10, {
      filter: adminPb.filter("author.name = {:name}", { name: "Ada" }),
      expand: "author",
    })
    assert.equal(list.totalItems, 1)
    assert.equal(list.items[0].expand.author.name, "Ada")

    const secretList = await booksService.getList(1, 10, {
      filter: adminPb.filter("author.name = {:name}", { name: "Secret" }),
      expand: "author",
    })
    assert.equal(secretList.totalItems, 1)
    assert.equal(secretList.items[0].expand.author.name, "Secret")

    const byId = await booksService.getList(1, 10, {
      filter: adminPb.filter("author = {:id}", { id: ada.id }),
    })
    assert.equal(byId.totalItems, 1)
    assert.equal(byId.items[0].title, "Book One")

    await assert.rejects(
      booksService.getOne(one.id, { expand: "author.org.x.y.z.a.b" }),
      isClientError(400, (err) => {
        assert.ok(err.response.data.expand)
      }),
    )
    await assert.rejects(
      booksService.getOne(one.id, { expand: "title" }),
      isClientError(400, (err) => {
        assert.ok(err.response.data.expand)
      }),
    )
  })

  await step("guest expand respects the target view rule", async () => {
    const guest = client(baseUrl)
    const one = await guest
      .collection("sdk_rel_books")
      .getFirstListItem('title = "Book One"')
    const expanded = await guest
      .collection("sdk_rel_books")
      .getOne(one.id, { expand: "author" })
    assert.equal(expanded.expand.author.name, "Ada")

    const guestOne = await guest
      .collection("sdk_rel_books")
      .getOne(secretBook.id, { expand: "author" })
    assert.equal(guestOne.expand, undefined)

    const secretFilter = await guest
      .collection("sdk_rel_books")
      .getList(1, 10, {
        filter: guest.filter("author.name = {:name}", { name: "Secret" }),
      })
    assert.equal(secretFilter.totalItems, 0)

    const hiddenFilter = await guest
      .collection("sdk_rel_books")
      .getList(1, 10, {
        filter: guest.filter("author.secret = {:value}", { value: "secret-value" }),
      })
    assert.equal(hiddenFilter.totalItems, 0)

    const adminHidden = await booksService.getList(1, 10, {
      filter: adminPb.filter("author.secret = {:value}", { value: "secret-value" }),
    })
    assert.equal(adminHidden.totalItems, 1)
  })

  await step("back-relations and multi-hop filters use indexed relations", async () => {
	const backExpanded = await booksService.getOne(
		firstBook.id,
		{ expand: "sdk_rel_comments_via_book" },
	)
	assert.equal(backExpanded.expand.sdk_rel_comments_via_book[0].body, "First comment")
	const byComment = await booksService.getList(1, 10, {
		filter: adminPb.filter(
			'sdk_rel_comments_via_book.body = {:body}',
			{ body: "First comment" },
		),
    })
    assert.equal(byComment.totalItems, 1)
    const byOrg = await booksService.getList(1, 10, {
      filter: adminPb.filter('author.org.name = {:name}', { name: "Acme" }),
    })
    assert.equal(byOrg.totalItems, 2)
    const tagBack = await tagsService.getOne(
      goTag.id,
      { expand: "sdk_rel_books_via_tags" },
    )
    assert.equal(tagBack.expand.sdk_rel_books_via_tags[0].title, "Book One")
  })

  await step("relation set modifiers append and subtract multi ids", async () => {
    const book = await booksService.getFirstListItem('title = "Book One"')
    const added = await booksService.update(book.id, { "tags+": rustTag.id })
    assert.deepEqual(added.tags, [goTag.id, rustTag.id])
    const removed = await booksService.update(book.id, { "tags-": goTag.id })
    assert.deepEqual(removed.tags, [rustTag.id])
  })

  await step("collection deletion is blocked while referenced", async () => {
    await assert.rejects(
      adminPb.collections.delete(orgs.id),
      isClientError(400, (err) => {
        assert.match(err.response.data.collection.message, /referenced/)
      }),
    )
  })

  await step("deleting a target record cascades to referencing records", async () => {
    const book = await booksService.getFirstListItem('title = "Book One"')
    await authorsService.delete(ada.id)
    await assert.rejects(booksService.getOne(book.id), isClientError(404))
  })

  await step("self-referential cascade deletes descendants", async () => {
    const employees = await adminPb.collections.create({
      id: "sdkrelemployees",
      name: "sdk_rel_employees",
      type: "base",
      fields: [
        { name: "name", type: "text", required: true },
        {
          name: "manager",
          type: "relation",
          collectionId: "sdkrelemployees",
          maxSelect: 1,
          cascadeDelete: true,
        },
      ],
      listRule: "",
      viewRule: "",
      createRule: "",
      updateRule: "",
      deleteRule: "",
    })
    const empService = adminPb.collection(employees.name)
    const manager = await empService.create({ name: "Manager" })
    const employee = await empService.create({ name: "Employee", manager: manager.id })
    const grandchild = await empService.create({ name: "Grandchild", manager: employee.id })
    await empService.delete(manager.id)
    await assert.rejects(empService.getOne(employee.id), isClientError(404))
    await assert.rejects(empService.getOne(grandchild.id), isClientError(404))
  })
}
